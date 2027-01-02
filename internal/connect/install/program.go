package install

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// userPath is the person's own PATH, as Windows keeps it for them.
type userPath interface {
	// Read returns "" if there is none. expand says that it holds names of
	// variables that Windows fills in, which has to be kept.
	Read() (value string, expand bool, err error)
	Write(value string, expand bool) error
}

// program is the command of Windows.
type program struct {
	path    string
	content []byte   // nil in a build without the command
	userDir userPath // nil where the person's PATH is left alone
	record  recordFile

	// Set by tests, for a program that runs and a virus scanner.
	rename   func(from, to string) error
	readBack func(name string) ([]byte, error)
}

var errNoProgram = errors.New("this build has no command line tool")

func hashOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// look returns the state of what is at the path, and the record.
func (p *program) look() (State, record, error) {
	known, err := p.record.read()
	if err != nil {
		return Missing, known, err
	}
	info, err := os.Lstat(p.path)
	if errors.Is(err, fs.ErrNotExist) {
		return Missing, known, nil
	}
	if err != nil {
		return Missing, known, fmt.Errorf("failed to look at %s: %w", p.path, err)
	}
	if !info.Mode().IsRegular() {
		return Foreign, known, nil
	}
	data, err := os.ReadFile(p.path)
	if err != nil {
		return Missing, known, fmt.Errorf("failed to read %s: %w", p.path, err)
	}
	switch hash := hashOf(data); {
	case p.content != nil && hash == hashOf(p.content):
		return Installed, known, nil
	case slices.Contains(known.Hashes, hash):
		return NeedsRepair, known, nil
	}
	return Foreign, known, nil
}

// Status implements Command.
func (p *program) Status() (Status, error) {
	status := Status{State: Missing, Path: p.path}
	state, _, err := p.look()
	if err != nil {
		return status, err
	}
	status.State = state
	status.Removable = state == Installed || state == NeedsRepair
	if p.userDir == nil {
		return status, nil
	}
	value, _, err := p.userDir.Read()
	if err != nil {
		return status, err
	}
	status.OnPath = slices.ContainsFunc(strings.Split(value, ";"), p.isFolder)
	return status, nil
}

func (p *program) isFolder(entry string) bool {
	return strings.EqualFold(strings.TrimRight(entry, `\/`), filepath.Dir(p.path))
}

// Install implements Command.
func (p *program) Install() error {
	changing.Lock()
	defer changing.Unlock()
	if p.content == nil {
		return errNoProgram
	}
	state, known, err := p.look()
	if err != nil {
		return err
	}
	if state == Foreign {
		return fmt.Errorf("failed to install at %s: %w", p.path, ErrForeign)
	}
	if state == Installed {
		known.Hashes = []string{hashOf(p.content)}
		err = p.record.write(known)
	} else {
		err = p.write(&known)
	}
	if err != nil {
		return err
	}
	return p.addToPath(known)
}

// write puts the program in place, whole or not at all.
func (p *program) write(known *record) (err error) {
	dir := filepath.Dir(p.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("failed to make the folder of the command: %w", err)
	}
	file, err := os.CreateTemp(dir, "cullsnap-*.new")
	if err != nil {
		return fmt.Errorf("failed to write the command: %w", err)
	}
	defer func() {
		if removeErr := os.Remove(file.Name()); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}()
	_, err = file.Write(p.content)
	if err := errors.Join(err, file.Close()); err != nil {
		return fmt.Errorf("failed to write the command: %w", err)
	}
	// A virus scanner may have changed or taken the file.
	readBack, rename := p.readBack, p.rename
	if readBack == nil {
		readBack = os.ReadFile
	}
	if rename == nil {
		rename = os.Rename
	}
	written, err := readBack(file.Name())
	if err != nil || hashOf(written) != hashOf(p.content) {
		return errors.Join(errors.New("the command could not be written as it is; a virus scanner may have stopped it"), err)
	}
	// With the old hash kept: Windows refuses the rename while the command runs.
	known.Hashes = with(known.Hashes, hashOf(p.content))
	if err := p.record.write(*known); err != nil {
		return err
	}
	if err := rename(file.Name(), p.path); err != nil {
		return fmt.Errorf("failed to put the command in place, which fails while it runs: %w", err)
	}
	known.Hashes = []string{hashOf(p.content)}
	return p.record.write(*known)
}

func (p *program) addToPath(known record) error {
	if p.userDir == nil {
		return nil
	}
	value, expand, err := p.userDir.Read()
	if err != nil {
		return err
	}
	if slices.ContainsFunc(strings.Split(value, ";"), p.isFolder) {
		return nil
	}
	// Everything that is there stays as it is, byte for byte.
	known.AddedPath = filepath.Dir(p.path)
	if value != "" && !strings.HasSuffix(value, ";") {
		known.AddedPath = ";" + known.AddedPath
	}
	if err := p.record.write(known); err != nil {
		return err
	}
	return p.userDir.Write(value+known.AddedPath, expand)
}

// Remove implements Command.
func (p *program) Remove() error {
	changing.Lock()
	defer changing.Unlock()
	state, known, err := p.look()
	if err != nil {
		return err
	}
	if state == Foreign {
		return fmt.Errorf("failed to remove %s: %w", p.path, ErrForeign)
	}
	if state != Missing {
		if err := os.Remove(p.path); err != nil {
			return fmt.Errorf("failed to remove the command, which fails while it runs: %w", err)
		}
	}
	if known.AddedPath != "" && p.userDir != nil {
		if err := p.removeFromPath(known.AddedPath); err != nil {
			return err
		}
	}
	return p.record.remove()
}

// removeFromPath takes out what was added: as it was added if it is still at
// the end, and otherwise only the entry of our folder.
func (p *program) removeFromPath(added string) error {
	value, expand, err := p.userDir.Read()
	if err != nil {
		return err
	}
	kept, atEnd := strings.CutSuffix(value, added)
	if !atEnd {
		kept = strings.Join(slices.DeleteFunc(strings.Split(value, ";"), p.isFolder), ";")
	}
	if kept == value {
		return nil
	}
	return p.userDir.Write(kept, expand)
}

// Refresh implements Command.
func (p *program) Refresh() error {
	changing.Lock()
	defer changing.Unlock()
	if p.content == nil {
		return nil
	}
	state, known, err := p.look()
	if err != nil || state != NeedsRepair {
		return err
	}
	return p.write(&known)
}
