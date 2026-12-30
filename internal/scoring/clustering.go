package scoring

import (
	"cullsnap/internal/logger"
	"math"
	"sort"
)

// DefaultClusterThreshold is how alike two groups of faces must be to count as
// the same person: the mean cosine similarity between their faces. It was
// measured with AuraFace on 488 photos of 160 people. At 0.35 no two people were
// mixed up, while 85% to 97% of the photos of one person ended up together,
// depending on the size of the face. Lower values start to mix people, which is
// harder to repair for the user than merging two groups.
const DefaultClusterThreshold float32 = 0.35

// maxClusterFaces is the number of faces that are compared with each other.
// The similarity table grows with its square. Further faces are only compared
// with the groups found so far.
const maxClusterFaces = 2000

// FaceClusterResult holds the faces and centroid embedding for a single cluster.
type FaceClusterResult struct {
	Faces    []FaceEmbedding
	Centroid []float32
}

// ClusterFacesAgglomerative groups face embeddings by person. Each face starts on
// its own, and the two most similar groups are joined until none are at least
// threshold alike. Groups are compared by the mean similarity of all their faces,
// because comparing averaged faces makes large groups look alike and swallow
// other people. The largest group comes first.
func ClusterFacesAgglomerative(faces []FaceEmbedding, threshold float32) []FaceClusterResult {
	return clusterFaces(faces, threshold, maxClusterFaces)
}

// clusterFaces compares the first limit faces with each other and adds the rest
// to the groups found.
func clusterFaces(faces []FaceEmbedding, threshold float32, limit int) []FaceClusterResult {
	if len(faces) == 0 {
		logger.Log.Debug("scoring: agglomerative clustering: no faces to cluster")
		return nil
	}

	compared := faces[:min(len(faces), limit)]
	members := make([][]int, len(compared))
	similarity := make([][]float32, len(compared))
	for i := range compared {
		members[i] = []int{i}
		similarity[i] = make([]float32, len(compared))
	}
	for i := range compared {
		for j := i + 1; j < len(compared); j++ {
			sim := CosineSim(compared[i].Embedding, compared[j].Embedding)
			similarity[i][j], similarity[j][i] = sim, sim
		}
	}

	// closest[i] is the group most similar to i, or -1. Keeping it avoids
	// searching the whole table for every merge.
	closest := make([]int, len(compared))
	findClosest := func(i int) {
		closest[i] = -1
		for j := range members {
			if j != i && members[j] != nil && (closest[i] < 0 || similarity[i][j] > similarity[i][closest[i]]) {
				closest[i] = j
			}
		}
	}
	for i := range members {
		findClosest(i)
	}

	for {
		best := -1
		for i := range members {
			if members[i] != nil && closest[i] >= 0 &&
				(best < 0 || similarity[i][closest[i]] > similarity[best][closest[best]]) {
				best = i
			}
		}
		if best < 0 || similarity[best][closest[best]] < threshold {
			break
		}

		other := closest[best]
		bestSize, otherSize := float32(len(members[best])), float32(len(members[other]))
		for k := range members {
			if k == best || k == other || members[k] == nil {
				continue
			}
			mean := (similarity[best][k]*bestSize + similarity[other][k]*otherSize) / (bestSize + otherSize)
			similarity[best][k], similarity[k][best] = mean, mean
		}
		members[best] = append(members[best], members[other]...)
		members[other] = nil

		findClosest(best)
		for k := range members {
			// A mean never exceeds the larger of the two, so other groups keep
			// their closest one unless it was part of this merge.
			if members[k] != nil && (closest[k] == best || closest[k] == other) {
				findClosest(k)
			}
		}
	}

	var result []FaceClusterResult
	for _, indexes := range members {
		if indexes == nil {
			continue
		}
		cluster := FaceClusterResult{}
		for _, i := range indexes {
			cluster.Faces = append(cluster.Faces, copyEmbeddingFace(compared[i]))
		}
		cluster.Centroid = averageEmbeddings(cluster.Faces)
		result = append(result, cluster)
	}
	for _, face := range faces[len(compared):] {
		result = addToClosestCluster(result, face, threshold)
	}

	sort.SliceStable(result, func(i, j int) bool {
		return len(result[i].Faces) > len(result[j].Faces)
	})

	logger.Log.Info("scoring: agglomerative clustering complete",
		"inputFaces", len(faces),
		"clusters", len(result),
		"threshold", threshold,
	)

	return result
}

// addToClosestCluster puts face into the group it resembles most, or into a new
// one. Embeddings have length one, so the product with the average embedding of
// a group is the mean similarity to its faces.
func addToClosestCluster(clusters []FaceClusterResult, face FaceEmbedding, threshold float32) []FaceClusterResult {
	best, bestSim := -1, threshold
	for i := range clusters {
		if sim := dot(clusters[i].Centroid, face.Embedding); sim >= bestSim {
			best, bestSim = i, sim
		}
	}
	if best < 0 {
		return append(clusters, FaceClusterResult{
			Faces:    []FaceEmbedding{copyEmbeddingFace(face)},
			Centroid: copyEmbedding(face.Embedding),
		})
	}

	cluster := &clusters[best]
	size := float32(len(cluster.Faces))
	for i, v := range face.Embedding {
		cluster.Centroid[i] = (cluster.Centroid[i]*size + v) / (size + 1)
	}
	cluster.Faces = append(cluster.Faces, copyEmbeddingFace(face))
	return clusters
}

// dot returns the dot product, or 0 if the lengths differ.
func dot(a, b []float32) float32 {
	if len(a) != len(b) {
		return 0
	}
	var sum float32
	for i := range a {
		sum += a[i] * b[i]
	}
	return sum
}

// CosineSim computes the cosine similarity between two float32 vectors.
// Returns 0 for empty or length-mismatched inputs.
func CosineSim(a, b []float32) float32 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}

	var dot, normA, normB float64
	for i := range a {
		fa, fb := float64(a[i]), float64(b[i])
		dot += fa * fb
		normA += fa * fa
		normB += fb * fb
	}

	denom := math.Sqrt(normA) * math.Sqrt(normB)
	if denom == 0 {
		return 0
	}

	return float32(dot / denom)
}

// copyEmbedding returns a shallow copy of an embedding slice.
func copyEmbedding(e []float32) []float32 {
	if e == nil {
		return nil
	}
	dst := make([]float32, len(e))
	copy(dst, e)
	return dst
}

// copyEmbeddingFace returns a copy of a FaceEmbedding with its embedding slice duplicated.
func copyEmbeddingFace(f FaceEmbedding) FaceEmbedding {
	return FaceEmbedding{
		PhotoPath:   f.PhotoPath,
		DetectionID: f.DetectionID,
		Embedding:   copyEmbedding(f.Embedding),
	}
}

// averageEmbeddings computes the element-wise mean of all face embeddings.
// Returns nil if faces is empty or no face has an embedding.
func averageEmbeddings(faces []FaceEmbedding) []float32 {
	if len(faces) == 0 {
		return nil
	}

	dim := 0
	for _, f := range faces {
		if len(f.Embedding) > 0 {
			dim = len(f.Embedding)
			break
		}
	}
	if dim == 0 {
		return nil
	}

	sum := make([]float64, dim)
	count := 0
	for _, f := range faces {
		if len(f.Embedding) != dim {
			continue
		}
		for i, v := range f.Embedding {
			sum[i] += float64(v)
		}
		count++
	}
	if count == 0 {
		return nil
	}

	result := make([]float32, dim)
	for i, s := range sum {
		result[i] = float32(s / float64(count))
	}
	return result
}
