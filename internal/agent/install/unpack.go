package install

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// limits bounds what one agent may unpack to.
type limits struct {
	files int
	bytes int64
}

var defaultLimits = limits{files: 20_000, bytes: 1536 << 20}

// reservedNames are names Windows gives to devices, with any ending.
var reservedNames = map[string]bool{
	"con": true, "prn": true, "aux": true, "nul": true, "conin$": true, "conout$": true,
	"com1": true, "com2": true, "com3": true, "com4": true, "com5": true, "com6": true, "com7": true, "com8": true, "com9": true,
	"lpt1": true, "lpt2": true, "lpt3": true, "lpt4": true, "lpt5": true, "lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true,
}

// unpacker writes the archives of one agent into its folder. It remembers every
// name across archives, so that no package can write over another's file.
type unpacker struct {
	root   string
	limits limits
	files  int
	bytes  int64
	// names holds every path in lower case, with its spelling and whether it is a
	// folder, because two names that differ only in case are one file on most
	// computers.
	names map[string]entryName
}

type entryName struct {
	spelled string
	folder  bool
}

func newUnpacker(root string, l limits) *unpacker {
	return &unpacker{root: root, limits: l, names: make(map[string]entryName)}
}

// archive unpacks the file into the folder below the root. strip says whether to
// drop the first folder of every name, as npm's packages have one.
func (u *unpacker) archive(ctx context.Context, file, address, folder string, strip bool) error {
	name := strings.ToLower(path.Base(address))
	if strings.HasSuffix(name, ".zip") {
		return u.zip(ctx, file, folder, strip)
	}
	f, err := os.Open(file)
	if err != nil {
		return fmt.Errorf("failed to open the download: %w", err)
	}
	defer f.Close() //nolint:errcheck // read-only file

	var reader io.Reader
	switch {
	case strings.HasSuffix(name, ".tgz"), strings.HasSuffix(name, ".tar.gz"):
		gz, err := gzip.NewReader(f)
		if err != nil {
			return fmt.Errorf("failed to read %s: %w", name, err)
		}
		reader = gz
	case strings.HasSuffix(name, ".tar.bz2"):
		reader = bzip2.NewReader(f)
	default:
		return fmt.Errorf("%s is not an archive CullSnap can unpack", name)
	}
	return u.tar(ctx, tar.NewReader(reader), folder, strip)
}

func (u *unpacker) tar(ctx context.Context, archive *tar.Reader, folder string, strip bool) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("failed to read the archive: %w", err)
		}
		switch header.Typeflag {
		case tar.TypeDir:
			err = u.directory(header.Name, folder, strip)
		case tar.TypeReg:
			err = u.file(header.Name, folder, strip, header.FileInfo().Mode(), archive)
		case tar.TypeXGlobalHeader:
		default:
			// Links could point anywhere; devices and pipes are no part of a program.
			err = fmt.Errorf("the archive holds %q, which is neither a file nor a folder", header.Name)
		}
		if err != nil {
			return err
		}
	}
}

func (u *unpacker) zip(ctx context.Context, file, folder string, strip bool) error {
	archive, err := zip.OpenReader(file)
	if err != nil {
		return fmt.Errorf("failed to read the archive: %w", err)
	}
	defer archive.Close() //nolint:errcheck // read-only file

	for _, entry := range archive.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		mode := entry.Mode()
		switch {
		case mode.IsDir():
			err = u.directory(entry.Name, folder, strip)
		case mode.IsRegular():
			err = u.zipFile(entry, folder, strip)
		default:
			err = fmt.Errorf("the archive holds %q, which is neither a file nor a folder", entry.Name)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (u *unpacker) zipFile(entry *zip.File, folder string, strip bool) error {
	content, err := entry.Open()
	if err != nil {
		return fmt.Errorf("failed to read %q from the archive: %w", entry.Name, err)
	}
	defer content.Close() //nolint:errcheck // read-only
	return u.file(entry.Name, folder, strip, entry.Mode(), content)
}

// target checks the name from an archive and returns it relative to the root. An
// empty result means there is nothing to create.
func (u *unpacker) target(name, folder string, strip bool) (string, error) {
	clean := strings.TrimSuffix(strings.TrimPrefix(name, "./"), "/")
	// Checked before anything is stripped or joined, so that nothing is hidden by it.
	if clean == "" || clean == "." {
		return "", nil
	}
	if clean != path.Clean(clean) || path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("the archive holds the path %q, which leaves its folder", name)
	}
	if strip {
		var ok bool
		if _, clean, ok = strings.Cut(clean, "/"); !ok {
			return "", nil
		}
	}
	for _, part := range strings.Split(clean, "/") {
		stem, _, _ := strings.Cut(strings.ToLower(part), ".")
		if reservedNames[strings.TrimRight(stem, " ")] || strings.ContainsAny(part, `<>:"\|?*`) ||
			strings.ContainsFunc(part, func(r rune) bool { return r < 0x20 }) ||
			strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return "", fmt.Errorf("the archive holds the name %q, which Windows can't store", part)
		}
	}
	return path.Join(folder, clean), nil
}

// claim notes a path and the folders above it.
func (u *unpacker) claim(rel string, folder bool) error {
	for name, isFolder := rel, folder; name != "."; name, isFolder = path.Dir(name), true {
		key := strings.ToLower(name)
		known, ok := u.names[key]
		if !ok {
			u.names[key] = entryName{spelled: name, folder: isFolder}
			continue
		}
		if known.spelled != name || !known.folder || !isFolder {
			return fmt.Errorf("the archives hold both %q and %q", known.spelled, name)
		}
	}
	u.files++
	if u.files > u.limits.files {
		return fmt.Errorf("the agent has more than %d files", u.limits.files)
	}
	return nil
}

func (u *unpacker) directory(name, folder string, strip bool) error {
	rel, err := u.target(name, folder, strip)
	if err != nil || rel == "" {
		return err
	}
	if err := u.claim(rel, true); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(u.root, filepath.FromSlash(rel)), 0o755); err != nil {
		return fmt.Errorf("failed to create a folder: %w", err)
	}
	return nil
}

func (u *unpacker) file(name, folder string, strip bool, mode fs.FileMode, content io.Reader) (err error) {
	rel, err := u.target(name, folder, strip)
	if err != nil || rel == "" {
		return err
	}
	if err := u.claim(rel, false); err != nil {
		return err
	}
	full := filepath.Join(u.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return fmt.Errorf("failed to create a folder: %w", err)
	}
	perm := fs.FileMode(0o644)
	if mode&0o111 != 0 {
		perm = 0o755
	}
	out, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return fmt.Errorf("failed to create %q: %w", rel, err)
	}
	defer func() {
		if closeErr := out.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("failed to write %q: %w", rel, closeErr)
		}
	}()
	n, err := io.Copy(out, io.LimitReader(content, u.limits.bytes-u.bytes+1))
	if err != nil {
		return fmt.Errorf("failed to unpack %q: %w", rel, err)
	}
	u.bytes += n
	if u.bytes > u.limits.bytes {
		return fmt.Errorf("the agent is larger than %d bytes", u.limits.bytes)
	}
	return nil
}
