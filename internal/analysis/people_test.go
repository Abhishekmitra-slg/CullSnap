package analysis

import (
	"context"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"fmt"
	"image"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNameFaceGroups_FreshNumbers(t *testing.T) {
	face := func(id int64) scoring.FaceClusterResult {
		return scoring.FaceClusterResult{Faces: []scoring.FaceEmbedding{{DetectionID: id}}}
	}
	previous := []storage.FaceCluster{{ID: 7, Label: "Person 1"}}
	groups := nameFaceGroups([]scoring.FaceClusterResult{face(10), face(11), face(12)}, previous, map[int64]int64{
		11: 7,
		12: 99, // an earlier group that no longer exists
	})
	var labels []string
	for _, g := range groups {
		labels = append(labels, g.label)
	}
	if want := "[Person 2 Person 1 Person 3]"; fmt.Sprint(labels) != want {
		t.Errorf("labels = %v, want %s", labels, want)
	}
}

func TestEarlierPerson(t *testing.T) {
	first, second := int64(1), int64(2)
	previous := []storage.FaceDetection{
		{ClusterID: &first, BboxX: 0, BboxY: 0, BboxW: 40, BboxH: 40},
		{ClusterID: &second, BboxX: 30, BboxY: 0, BboxW: 40, BboxH: 40},
		{BboxX: 200, BboxY: 0, BboxW: 40, BboxH: 40},
	}
	for name, tt := range map[string]struct {
		box  image.Rectangle
		want int64 // 0 for nobody
	}{
		"closest of two":            {image.Rect(27, 0, 67, 40), 2},
		"slightly different size":   {image.Rect(0, 0, 34, 44), 1},
		"touching only":             {image.Rect(0, 30, 40, 70), 0},
		"face that was in no group": {image.Rect(200, 0, 240, 40), 0},
		"empty box":                 {image.Rectangle{}, 0},
	} {
		got := EarlierPerson(tt.box, previous)
		if (got == nil) != (tt.want == 0) || (got != nil && *got != tt.want) {
			t.Errorf("%s: got %v, want %d", name, got, tt.want)
		}
	}
}

func TestANewPhotoEndsTheFacesOfTheOneBefore(t *testing.T) {
	s := &Service{}
	first, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.replaceFaceRead(cancel)
	s.replaceFaceRead(func() {})
	require.ErrorIs(t, first.Err(), context.Canceled)
}
