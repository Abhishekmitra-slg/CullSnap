package outbound

import (
	"bytes"
	"context"
	"cullsnap/internal/logger"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	if err := logger.Init(os.DevNull); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func filled(width, height int, c color.Color) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	return img
}

func source(img image.Image) Source {
	return func(context.Context, string) (image.Image, error) { return img, nil }
}

func TestMake_Sizes(t *testing.T) {
	tests := []struct {
		name                  string
		width, height, edge   int
		wantWidth, wantHeight int
	}{
		{"landscape is shrunk", 1600, 1067, LongEdge, 1024, 682},
		{"portrait is shrunk", 1067, 1600, LongEdge, 682, 1024},
		{"square is shrunk", 1600, 1600, LongEdge, 1024, 1024},
		{"small is not enlarged", 300, 200, LongEdge, 300, 200},
		{"exactly the edge", 1024, 768, LongEdge, 1024, 768},
		{"largest edge", 2000, 1000, MaxLongEdge, 1600, 800},
		{"smallest edge", 400, 200, 1, 1, 1},
		{"very narrow keeps a row", 1600, 2, 100, 100, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Make(context.Background(), source(filled(tt.width, tt.height, color.Gray{Y: 90})), "p.jpg", tt.edge)
			require.NoError(t, err)
			assert.Equal(t, tt.wantWidth, got.Width)
			assert.Equal(t, tt.wantHeight, got.Height)
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(got.JPEG))
			require.NoError(t, err)
			assert.Equal(t, tt.wantWidth, cfg.Width)
			assert.Equal(t, tt.wantHeight, cfg.Height)
		})
	}
}

func TestMake_Pixels(t *testing.T) {
	// A sub-image starts away from 0,0, which the flattening must follow.
	sub := image.NewNRGBA(image.Rect(0, 0, 80, 80))
	draw.Draw(sub, image.Rect(40, 40, 80, 80), image.NewUniform(color.NRGBA{R: 255, A: 255}), image.Point{}, draw.Src)

	tests := []struct {
		name string
		img  image.Image
		want color.RGBA
	}{
		{"fully transparent becomes white", filled(40, 40, color.NRGBA{}), color.RGBA{R: 255, G: 255, B: 255}},
		{"half transparent black becomes gray", filled(40, 40, color.NRGBA{A: 128}), color.RGBA{R: 127, G: 127, B: 127}},
		{"opaque is kept", filled(40, 40, color.NRGBA{B: 255, A: 255}), color.RGBA{B: 255}},
		{"sub-image", sub.SubImage(image.Rect(40, 40, 80, 80)), color.RGBA{R: 255}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Make(context.Background(), source(tt.img), "p.png", LongEdge)
			require.NoError(t, err)
			img, err := jpeg.Decode(bytes.NewReader(got.JPEG))
			require.NoError(t, err)
			r, g, b, _ := img.At(20, 20).RGBA()
			assert.InDelta(t, tt.want.R, r>>8, 3, "red")
			assert.InDelta(t, tt.want.G, g>>8, 3, "green")
			assert.InDelta(t, tt.want.B, b>>8, 3, "blue")
		})
	}
}

func TestMake_Errors(t *testing.T) {
	broken := errors.New("broken file")
	good := source(filled(10, 10, color.White))
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	tests := []struct {
		name      string
		ctx       context.Context
		load      Source
		edge      int
		wantIs    error
		wantLoads int
	}{
		{"edge zero", context.Background(), good, 0, nil, 0},
		{"edge negative", context.Background(), good, -1, nil, 0},
		{"edge too large", context.Background(), good, MaxLongEdge + 1, nil, 0},
		{"no loader", context.Background(), nil, LongEdge, nil, 0},
		{"cancelled before", cancelled, good, LongEdge, context.Canceled, 0},
		{"load fails", context.Background(), func(context.Context, string) (image.Image, error) { return nil, broken }, LongEdge, broken, 1},
		{"no image", context.Background(), source(nil), LongEdge, nil, 1},
		{"empty image", context.Background(), source(image.NewRGBA(image.Rectangle{})), LongEdge, nil, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loads := 0
			load := tt.load
			if load != nil {
				load = func(ctx context.Context, path string) (image.Image, error) {
					loads++
					return tt.load(ctx, path)
				}
			}
			got, err := Make(tt.ctx, load, "p.jpg", tt.edge)
			require.Error(t, err)
			if tt.wantIs != nil {
				assert.ErrorIs(t, err, tt.wantIs)
			}
			assert.Equal(t, Picture{}, got)
			assert.Equal(t, tt.wantLoads, loads)
		})
	}
}

func TestMake_CancelledWhileLoading(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	load := func(got context.Context, path string) (image.Image, error) {
		assert.Equal(t, ctx, got)
		assert.Equal(t, "p.jpg", path)
		cancel()
		return filled(10, 10, color.White), nil
	}
	got, err := Make(ctx, load, "p.jpg", LongEdge)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, Picture{}, got)
}

// The type is the allow-list of camera values: a new field has to be a decision.
func TestFacts_AllowList(t *testing.T) {
	var names []string
	for _, f := range reflect.VisibleFields(reflect.TypeFor[Facts]()) {
		names = append(names, f.Name)
	}
	assert.Equal(t, []string{"FocalLengthMM", "Aperture", "ShutterSec", "ISO"}, names)

	empty, err := json.Marshal(Facts{})
	require.NoError(t, err)
	assert.JSONEq(t, `{}`, string(empty))
}
