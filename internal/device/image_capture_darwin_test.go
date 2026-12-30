//go:build darwin

package device

import (
	"slices"
	"strings"
	"testing"
)

func TestImageCaptureArgs(t *testing.T) {
	dir := `/Users/me/Pictures/a "quoted" \ folder`
	got := imageCaptureArgs(dir)
	if want := []string{"-e", imageCaptureScript, dir}; !slices.Equal(got, want) {
		t.Errorf("imageCaptureArgs = %q, want %q", got, want)
	}
	if !strings.HasPrefix(imageCaptureScript, "on run argv") || !strings.Contains(imageCaptureScript, "item 1 of argv") {
		t.Errorf("the script does not take the folder as an argument:\n%s", imageCaptureScript)
	}
}
