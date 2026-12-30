package raw

import (
	"bytes"
	"image/jpeg"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Temporary: reports what the readers find in real camera files. Removed before merge.
func TestReportSamples(t *testing.T) {
	dir := os.Getenv("RAW_SAMPLES")
	if dir == "" {
		t.Skip("RAW_SAMPLES not set")
	}
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name, _ := filepath.Rel(dir, path)
		data, err := ExtractPreview(path)
		result := "FAIL"
		if err == nil {
			cfg, derr := jpeg.DecodeConfig(bytes.NewReader(data))
			if derr != nil {
				result = "UNDECODABLE " + derr.Error()
			} else {
				result = strings.TrimSpace(strings.Join([]string{"OK", strconv.Itoa(cfg.Width) + "x" + strconv.Itoa(cfg.Height), strconv.Itoa(len(data)) + "B"}, " "))
			}
		} else {
			result += " " + err.Error()
		}
		tags, _ := exec.Command("exiftool", "-a", "-G1", "-s", "-PreviewImage", "-JpgFromRaw", "-JpgFromRaw2", "-OtherImage", "-ThumbnailImage", "-PreviewTIFF", path).Output()
		summary := []string{}
		for _, line := range strings.Split(string(tags), "\n") {
			if f := strings.Fields(line); len(f) > 1 {
				size := ""
				for i, w := range f {
					if w == "data" && i+1 < len(f) {
						size = f[i+1]
					}
				}
				summary = append(summary, f[0]+f[1]+"="+size)
			}
		}
		t.Logf("REPORT | %s | %s | exiftool: %s", name, result, strings.Join(summary, " "))
		return nil
	})
}
