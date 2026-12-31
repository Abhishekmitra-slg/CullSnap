package outbound

// Facts are the only camera values that may be sent. The type is the allow-list:
// place, date, serial numbers and names have no field. Own keys send none of them.
type Facts struct {
	FocalLengthMM float64 `json:"focalLengthMM,omitempty"`
	Aperture      float64 `json:"aperture,omitempty"`
	ShutterSec    float64 `json:"shutterSec,omitempty"`
	ISO           int     `json:"iso,omitempty"`
}
