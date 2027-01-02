// Package scoring runs CullSnap's own small models on this computer: faces, people,
// eyes and sharpness. The pipeline runs plugins from a registry on ONNX Runtime,
// without cgo, and groups the faces it found into people.
package scoring
