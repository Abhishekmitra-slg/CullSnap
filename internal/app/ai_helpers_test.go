package app

import (
	"math"
	"strings"
	"testing"
)

// TestMaxInt verifies maxInt returns the larger of two ints.
func TestMaxInt(t *testing.T) {
	if got := maxInt(3, 7); got != 7 {
		t.Errorf("maxInt(3,7) = %d, want 7", got)
	}
	if got := maxInt(7, 3); got != 7 {
		t.Errorf("maxInt(7,3) = %d, want 7", got)
	}
	if got := maxInt(5, 5); got != 5 {
		t.Errorf("maxInt(5,5) = %d, want 5", got)
	}
}

// TestMinInt verifies minInt returns the smaller of two ints.
func TestMinInt(t *testing.T) {
	if got := minInt(3, 7); got != 3 {
		t.Errorf("minInt(3,7) = %d, want 3", got)
	}
	if got := minInt(7, 3); got != 3 {
		t.Errorf("minInt(7,3) = %d, want 3", got)
	}
	if got := minInt(5, 5); got != 5 {
		t.Errorf("minInt(5,5) = %d, want 5", got)
	}
}

// TestWorkerCount verifies workerCount returns a value in [1, 8].
func TestWorkerCount(t *testing.T) {
	n := workerCount()
	if n < 1 || n > 8 {
		t.Errorf("workerCount() = %d, want in [1, 8]", n)
	}
}

// TestFloat32SliceToBytes_RoundTrip verifies that encoding then decoding returns
// the original slice.
func TestFloat32SliceToBytes_RoundTrip(t *testing.T) {
	original := []float32{0.0, 1.0, -1.0, 3.14, math.MaxFloat32}

	encoded := float32SliceToBytes(original)
	if len(encoded) != len(original)*4 {
		t.Fatalf("encoded length = %d, want %d", len(encoded), len(original)*4)
	}

	decoded := bytesToFloat32Slice(encoded)
	if len(decoded) != len(original) {
		t.Fatalf("decoded length = %d, want %d", len(decoded), len(original))
	}

	for i, v := range original {
		if decoded[i] != v {
			t.Errorf("decoded[%d] = %v, want %v", i, decoded[i], v)
		}
	}
}

// TestFloat32SliceToBytes_Empty verifies empty slice produces empty byte slice.
func TestFloat32SliceToBytes_Empty(t *testing.T) {
	if got := float32SliceToBytes(nil); len(got) != 0 {
		t.Errorf("float32SliceToBytes(nil) len = %d, want 0", len(got))
	}
}

// TestBytesToFloat32Slice_BadLength verifies nil is returned for non-multiple-of-4 input.
func TestBytesToFloat32Slice_BadLength(t *testing.T) {
	if got := bytesToFloat32Slice([]byte{1, 2, 3}); got != nil {
		t.Errorf("bytesToFloat32Slice(3 bytes) = %v, want nil", got)
	}
}

// TestBytesToFloat32Slice_Empty verifies empty bytes produce empty float slice.
func TestBytesToFloat32Slice_Empty(t *testing.T) {
	got := bytesToFloat32Slice([]byte{})
	if len(got) != 0 {
		t.Errorf("bytesToFloat32Slice(empty) len = %d, want 0", len(got))
	}
}

// TestAnalysisPreflight covers issue #165: on Windows the analysis could never
// start, and the user was told to download models that cannot run there.
func TestAnalysisPreflight(t *testing.T) {
	tests := []struct {
		name                                      string
		enabled, platformSupported, plugin, files bool
		wantSubstr                                string // empty means analysis may start
	}{
		{"ready", true, true, true, true, ""},
		{"disabled", false, true, true, true, "disabled"},
		{"models missing", true, true, false, false, "Download"},
		{"models damaged", true, true, false, true, "could not be loaded"},
		{"unsupported platform", true, false, false, false, "not supported on Windows"},
		{"disabled wins over unsupported", false, false, false, false, "disabled"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := analysisPreflight(tc.enabled, tc.platformSupported, tc.plugin, tc.files)
			if tc.wantSubstr == "" {
				if err != nil {
					t.Fatalf("analysisPreflight() = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Fatalf("analysisPreflight() = %v, want error containing %q", err, tc.wantSubstr)
			}
		})
	}
}

func TestScoringFailure(t *testing.T) {
	tests := []struct {
		failed, scored, skipped int
		wantSubstr              string // empty means that nothing failed
		wantStop                bool
	}{
		{0, 5, 0, "", false},
		{1, 4, 0, "1 photo could not", false},
		{2, 0, 7, "2 photos could not", false}, // the others were analysed earlier
		{5, 0, 0, "The photos could not", true},
	}
	for _, tc := range tests {
		message, stop := scoringFailure(tc.failed, tc.scored, tc.skipped)
		if stop != tc.wantStop || (message == "") != (tc.wantSubstr == "") || !strings.Contains(message, tc.wantSubstr) {
			t.Errorf("scoringFailure(%d, %d, %d) = %q, %v", tc.failed, tc.scored, tc.skipped, message, stop)
		}
	}
}
