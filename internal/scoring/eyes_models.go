package scoring

// The models of the eye check are Google's MediaPipe Face Mesh V2 and Blendshape V2
// (Apache-2.0), converted to ONNX without new training. The URLs name the exact
// commit of the converter's repository.
const (
	meshModelName   = "facemesh_v2"
	meshModelURL    = "https://raw.githubusercontent.com/tomasmach/nuzky-models/c5bf61af6c0e55cf488e1a43c6faa322a8457343/face-landmarks-v2.onnx"
	meshModelSHA256 = "6fc4bae7e3e2c5c0870e8d1b764839c7dcefee7e96c874b454da8be514e19f47"
	meshModelFile   = "face_mesh_v2.onnx"
	meshModelSize   = 4_831_591

	blinkModelName   = "blendshapes_v2"
	blinkModelURL    = "https://raw.githubusercontent.com/tomasmach/nuzky-models/c5bf61af6c0e55cf488e1a43c6faa322a8457343/face-blendshapes-v2.onnx"
	blinkModelSHA256 = "74029fcef4076695dd1129d9c45a3d766532745868bd1eb3cc1deff87e7d6d66"
	blinkModelFile   = "face_blendshapes_v2.onnx"
	blinkModelSize   = 1_822_957
)

// eyeModels lists what the eye check downloads.
func eyeModels() []ModelSpec {
	return []ModelSpec{
		{Name: meshModelName, Filename: meshModelFile, URL: meshModelURL, SHA256: meshModelSHA256, Size: meshModelSize, Optional: true},
		{Name: blinkModelName, Filename: blinkModelFile, URL: blinkModelURL, SHA256: blinkModelSHA256, Size: blinkModelSize, Optional: true},
	}
}
