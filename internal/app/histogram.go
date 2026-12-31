package app

import (
	cullImage "cullsnap/internal/image"
	"errors"
)

// GetHistogram returns how the brightness and the colours of a photo are spread:
// four curves of 64 counts, brightness, red, green and blue. It is counted here,
// since the page may not read the pixels of what the media server sends.
func (a *App) GetHistogram(path string) (_ []int, err error) {
	ctx, end, err := a.begin("histogram")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	if a.LargePicture == nil {
		return nil, errors.New("photos cannot be read")
	}
	file, err := a.LargePicture(ctx, path)
	if err != nil {
		return nil, err
	}
	return cullImage.Histogram(file)
}
