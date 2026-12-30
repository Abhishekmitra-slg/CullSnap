package imports

import (
	"errors"
	"io/fs"
	"time"
)

// ErrDead is what every change returns after a simulated crash.
var ErrDead = errors.New("the machine has stopped")

// CopyFile is the file that a copy is written to, for tests that replace Create.
type CopyFile = copyTarget

// Ops lets tests replace the calls that change the disk.
type Ops struct {
	Rename    func(from, to string) error
	Remove    func(path string) error
	Create    func(path string) (CopyFile, error)
	FreeSpace func(path string) (uint64, error)
}

// Replace swaps the calls that are set in replace and returns the previous ones.
func (m *Mover) Replace(replace Ops) Ops {
	previous := Ops{m.ops.rename, m.ops.remove, m.ops.create, m.ops.freeSpace}
	if replace.Rename != nil {
		m.ops.rename = replace.Rename
	}
	if replace.Remove != nil {
		m.ops.remove = replace.Remove
	}
	if replace.Create != nil {
		m.ops.create = replace.Create
	}
	if replace.FreeSpace != nil {
		m.ops.freeSpace = replace.FreeSpace
	}
	return previous
}

// CrashAfter makes the disk and the journal stop working once limit changes
// have been made, as if the machine stopped there. It returns the number of
// changes made so far.
func (m *Mover) CrashAfter(limit int) (changes func() int) {
	count := 0
	do := func(change func() error) error {
		if count >= limit {
			return ErrDead
		}
		err := change()
		count++
		return err
	}
	old := m.ops
	m.ops.rename = func(from, to string) error { return do(func() error { return old.rename(from, to) }) }
	m.ops.remove = func(path string) error { return do(func() error { return old.remove(path) }) }
	m.ops.removeAll = func(path string) error { return do(func() error { return old.removeAll(path) }) }
	m.ops.mkdir = func(path string, perm fs.FileMode) error { return do(func() error { return old.mkdir(path, perm) }) }
	m.ops.create = func(path string) (target copyTarget, err error) {
		err = do(func() error { target, err = old.create(path); return err })
		if err != nil {
			if target != nil {
				_ = target.Close()
			}
			return nil, err
		}
		return &crashFile{target, do}, nil
	}
	m.ops.chtimes = func(path string, a, b time.Time) error { return do(func() error { return old.chtimes(path, a, b) }) }
	m.ops.chmod = func(path string, mode fs.FileMode) error { return do(func() error { return old.chmod(path, mode) }) }
	m.ops.syncDir = func(path string) error { return do(func() error { return old.syncDir(path) }) }
	m.Journal = &crashJournal{m.Journal, do}
	return func() int { return count }
}

type crashFile struct {
	copyTarget
	do func(func() error) error
}

// Write stops halfway through the data when the machine stops.
func (f *crashFile) Write(p []byte) (n int, err error) {
	err = f.do(func() error { n, err = f.copyTarget.Write(p[:(len(p)+1)/2]); return err })
	if err != nil {
		return n, err
	}
	err = f.do(func() error { m, err := f.copyTarget.Write(p[n:]); n += m; return err })
	return n, err
}

func (f *crashFile) Sync() error { return f.do(f.copyTarget.Sync) }

type crashJournal struct {
	Journal
	do func(func() error) error
}

func (j *crashJournal) Plan(source, target string) (id int64, err error) {
	err = j.do(func() error { id, err = j.Journal.Plan(source, target); return err })
	return id, err
}

func (j *crashJournal) Retarget(id int64, target string) error {
	return j.do(func() error { return j.Journal.Retarget(id, target) })
}

func (j *crashJournal) MarkCopied(id int64) error {
	return j.do(func() error { return j.Journal.MarkCopied(id) })
}

func (j *crashJournal) MarkPlanned(id int64) error {
	return j.do(func() error { return j.Journal.MarkPlanned(id) })
}

func (j *crashJournal) Commit(id int64) error {
	return j.do(func() error { return j.Journal.Commit(id) })
}

func (j *crashJournal) Finish(id int64) error {
	return j.do(func() error { return j.Journal.Finish(id) })
}

func (j *crashJournal) ReplaceFolder(oldDir, newDir string) error {
	return j.do(func() error { return j.Journal.ReplaceFolder(oldDir, newDir) })
}
