package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type picture struct{ *bytes.Reader }

func (picture) Close() error { return nil }

func TestGetHistogram(t *testing.T) {
	a := photoInfoApp(t)
	a.ctx = context.Background()
	_, err := a.GetHistogram("/p/a.jpg")
	require.Error(t, err, "nothing reads photos")

	var encoded bytes.Buffer
	require.NoError(t, png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	a.LargePicture = func(_ context.Context, path string) (io.ReadSeekCloser, error) {
		if path != "/p/a.jpg" {
			return nil, errors.New("not open")
		}
		return picture{bytes.NewReader(encoded.Bytes())}, nil
	}

	counts, err := a.GetHistogram("/p/a.jpg")
	require.NoError(t, err)
	assert.Equal(t, 4, counts[0])

	_, err = a.GetHistogram("/elsewhere.jpg")
	require.ErrorContains(t, err, "not open")
}
