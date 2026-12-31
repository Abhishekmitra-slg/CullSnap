package install

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"
)

// TreeHash is the digest of a whole installed folder: the SHA-256 over the sorted
// lines "<sha256 of file>  <path>". Anything that is neither a regular file nor a
// folder is an error, so that a link added later is never followed.
func TreeHash(ctx context.Context, root string) (string, error) {
	var files []string
	// WalkDir does not follow links, and reports the root itself with Lstat.
	err := filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case file == root && !entry.IsDir():
			return fmt.Errorf("%s is not a folder", root)
		case entry.IsDir():
			return nil
		case !entry.Type().IsRegular():
			return fmt.Errorf("%s is neither a file nor a folder", file)
		}
		files = append(files, file)
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("failed to list the agent's files: %w", err)
	}

	lines := make([]string, len(files))
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(max(2, runtime.NumCPU()))
	for i, file := range files {
		group.Go(func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			digest, err := fileHash(file)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, file)
			if err != nil {
				return fmt.Errorf("failed to name %s: %w", file, err)
			}
			lines[i] = digest + "  " + filepath.ToSlash(rel) + "\n"
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return "", err
	}
	// By path, which starts after the digest and the two spaces.
	slices.SortFunc(lines, func(a, b string) int { return strings.Compare(a[66:], b[66:]) })
	sum := sha256.New()
	for _, line := range lines {
		_, _ = io.WriteString(sum, line)
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

func fileHash(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", fmt.Errorf("failed to open %s: %w", file, err)
	}
	defer f.Close() //nolint:errcheck // read-only file
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return "", fmt.Errorf("failed to read %s: %w", file, err)
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}
