package dedupe

import (
	"cullsnap/internal/exif"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestShutterSpeed(t *testing.T) {
	tests := []struct {
		num, den int64
		want     string
	}{
		{1, 200, "1/200s"},
		{10, 2000, "1/200s"},
		{10, 80000, "1/8000s"},
		{1, 3, "1/3s"},
		{3, 10, "0.3s"},
		{10, 25, "0.4s"},
		{25, 10, "2.5s"},
		{1, 1, "1.0s"},
		{30, 1, "30.0s"},
		{0, 1, ""},
		{1, 0, ""},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, shutterSpeed(exif.Rational{Num: tt.num, Den: tt.den}), "%d/%d", tt.num, tt.den)
	}
}
