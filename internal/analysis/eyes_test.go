package analysis

import (
	"cullsnap/internal/storage"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEyesVerdict(t *testing.T) {
	for blink, want := range map[float64]string{
		storage.EyeBlinkNotChecked: "",
		storage.EyeBlinkNotJudged:  "unsure",
		0:                          "",
		0.29:                       "",
		0.3:                        "unsure",
		0.5:                        "unsure",
		0.51:                       "closed",
		1:                          "closed",
	} {
		assert.Equal(t, want, EyesVerdict(blink), "blink %v", blink)
	}
}
