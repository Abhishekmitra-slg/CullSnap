// Package analysis is what CullSnap knows about the photos it analyzed: their
// scores, the faces in them and the people those belong to (Service), its own
// model that describes photos (Engine), describing and comparing them
// (Descriptions), and running an analysis with the models that score photos
// (Runner). A run that pays a provider is still in package app, see PaidRun.
package analysis

import (
	"context"
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"io"
	"sync"
)

// Store is what the service needs of the database.
type Store interface {
	Person() (trace.By, error)
	GetAIScore(photoPath string) (*storage.AIScore, error)
	GetAIScoresForFolder(folderPath string) ([]storage.AIScore, error)
	GetFaceDetections(photoPath string) ([]storage.FaceDetection, error)
	GetFaceDetectionsForCluster(clusterID int64) ([]storage.FaceDetection, error)
	GetFaceClusters(folderPath string) ([]storage.FaceCluster, error)
	GetAllFaceClusters(folderPath string) ([]storage.FaceCluster, error)
	GetFaceClusterPhotos(folderPath string) (map[int64][]string, error)
	ReplaceFaceClusters(by trace.By, folderPath string, people []storage.PersonFaces) error
	RenameFaceCluster(by trace.By, clusterID int64, label string) error
	MergeFaceClusters(by trace.By, sourceID, targetID int64) error
	UndoFaceMerge(by trace.By, targetID int64) (folderPath string, err error)
	LatestFaceMerge(folderPath string) (into int64, label string, err error)
	HideFaceCluster(by trace.By, clusterID int64, hidden bool) error
	GetVLMRankingsForFolder(folderPath string) ([]storage.VLMRankingGroupRow, error)
	DeleteVLMRanking(by trace.By, folderPath, groupLabel string) error
}

// PictureSource opens the whole picture of a photo, upright.
type PictureSource func(path string) (io.ReadSeekCloser, error)

// Deps is what the service is built from. The functions are for what is set, or
// can change, after the service is built.
type Deps struct {
	Store Store
	// Weights returns how the parts of a score are weighed now.
	Weights func() scoring.ScoreWeights
	// Thumbs returns the thumbnail cache, or nil before there is one.
	Thumbs func() *cullImage.ThumbCache
	// PathAllowed reports whether a path is in a folder that is open.
	PathAllowed func(path string) bool
	// FullPicture returns how to open whole pictures, or nil if that can't be done.
	FullPicture func() PictureSource
	// Undescribed lists the scored photos of a folder that the next analysis
	// would describe. Describing belongs to the run, which is not here yet.
	Undescribed func(folderPath string) []string
}

// Service answers what the analysis found.
type Service struct {
	store       Store
	weights     func() scoring.ScoreWeights
	thumbs      func() *cullImage.ThumbCache
	pathAllowed func(string) bool
	fullPicture func() PictureSource
	undescribed func(string) []string

	faceMu sync.Mutex
	// faceCancel ends the cutting of faces of the photo looked at before; under faceMu.
	faceCancel context.CancelFunc
}

// New returns the service. Every field of d has to be set.
func New(d Deps) *Service {
	return &Service{
		store: d.Store, weights: d.Weights, thumbs: d.Thumbs, pathAllowed: d.PathAllowed,
		fullPicture: d.FullPicture, undescribed: d.Undescribed,
	}
}
