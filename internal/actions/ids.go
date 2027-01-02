package actions

import (
	"strconv"
	"strings"
	"sync"
)

// IDs gives one caller short names for photos, people and groups of similar
// shots, so that no file name or person's name has to leave the app. A number is
// given at the first use and never given again.
type IDs struct {
	photos  idTable[string]
	people  idTable[int]
	groups  idTable[string]
	folders idTable[string]
}

// NewIDs returns an empty table.
func NewIDs() *IDs {
	return &IDs{
		photos:  idTable[string]{prefix: "p", kind: "photo"},
		people:  idTable[int]{prefix: "person", kind: "person"},
		groups:  idTable[string]{prefix: "group", kind: "group"},
		folders: idTable[string]{prefix: "folder", kind: "folder"},
	}
}

// Photo returns the id of the photo at path.
func (t *IDs) Photo(path string) string { return t.photos.id(path) }

// PhotoPath returns the path behind a photo's id.
func (t *IDs) PhotoPath(id string) (string, error) { return t.photos.value(id) }

// Folder returns the id of a folder.
func (t *IDs) Folder(path string) string { return t.folders.id(path) }

// FolderPath returns the folder behind an id.
func (t *IDs) FolderPath(id string) (string, error) { return t.folders.value(id) }

// Person returns the id of the person of a face cluster.
func (t *IDs) Person(cluster int) string { return t.people.id(cluster) }

// PersonCluster returns the face cluster behind a person's id.
func (t *IDs) PersonCluster(id string) (int, error) { return t.people.value(id) }

// Group returns the id of a group of similar shots. key is something of the group
// itself: a number that a search gives its groups starts over with the next one.
func (t *IDs) Group(key string) string { return t.groups.id(key) }

// GroupKey returns the group behind a group's id.
func (t *IDs) GroupKey(id string) (string, error) { return t.groups.value(id) }

type idTable[T comparable] struct {
	prefix, kind string

	mu      sync.Mutex
	numbers map[T]int
	values  []T // values[n-1] has the number n
}

func (t *idTable[T]) id(value T) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	n, known := t.numbers[value]
	if !known {
		if t.numbers == nil {
			t.numbers = map[T]int{}
		}
		t.values = append(t.values, value)
		n = len(t.values)
		t.numbers[value] = n
	}
	return t.prefix + strconv.Itoa(n)
}

func (t *idTable[T]) value(id string) (value T, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(id) > len(t.prefix) && id[:len(t.prefix)] == t.prefix {
		digits := id[len(t.prefix):]
		// Only the written form that id gave counts: not "p007" and not "p+7".
		if n, err := strconv.Atoi(digits); err == nil && n >= 1 && n <= len(t.values) && strconv.Itoa(n) == digits {
			return t.values[n-1], nil
		}
	}
	return value, Errorf(CodeUnknownID, "there is no %s with the id %q", t.kind, truncate(id, 40))
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	// A rune that the cut went through is dropped.
	return strings.ToValidUTF8(s[:max], "") + "…"
}
