package image

import (
	"context"
	"cullsnap/internal/logger"
	"image"
	"io"
	"sync"

	"github.com/shirou/gopsutil/v3/mem"
	"golang.org/x/sync/semaphore"
)

const (
	// bytesPerPixel is about what decoding and shrinking a photo needs at its peak: the
	// decoded picture, plus an upright copy for photos that were taken on their side.
	bytesPerPixel = 8

	minDecodeBudget = 512 << 20
)

// budget limits the memory that photos take up while they are decoded. A limit on the
// number of photos is not enough, because one of 100 megapixels needs 800 MB.
type budget struct {
	total int64
	free  *semaphore.Weighted
}

func newBudget(total int64) *budget {
	return &budget{total: total, free: semaphore.NewWeighted(total)}
}

// decodeBudget returns the budget that all photos share: an eighth of the memory of the
// computer, so that large photos on many processors leave room for other programs. It is
// replaced in tests.
var decodeBudget = sync.OnceValue(func() *budget {
	total := int64(minDecodeBudget)
	if memory, err := mem.VirtualMemory(); err != nil {
		logger.Log.Warn("image: failed to read the size of the memory", "error", err)
	} else {
		total = max(total, int64(memory.Total/8))
	}
	logger.Log.Debug("image: memory for decoding photos", "bytes", total)
	return newBudget(total)
})

// decodeSmaller decodes a photo and returns what shrink makes of it. It waits while the
// photos being decoded take up the memory set aside for them. shrink must return a copy,
// so that the full photo can be freed. The waiting ends when ctx is done.
func decodeSmaller(ctx context.Context, r io.ReadSeeker, upright bool, shrink func(image.Image) image.Image) (image.Image, error) {
	return decodeWhen(ctx, r, upright, nil, shrink)
}

// decodeWhen is decodeSmaller for a caller that is asked, once there is memory, whether
// to decode at all. From then on the decode runs to its end.
func decodeWhen(ctx context.Context, r io.ReadSeeker, upright bool, start func() error, shrink func(image.Image) image.Image) (image.Image, error) {
	pixels, err := checkSize(r)
	if err != nil {
		return nil, err
	}
	limit := decodeBudget()
	// A photo that needs more than everything waits until it is the only one.
	need := min(pixels*bytesPerPixel, limit.total)
	if err := limit.free.Acquire(ctx, need); err != nil {
		return nil, err
	}
	defer limit.free.Release(need)
	if start != nil {
		if err := start(); err != nil {
			return nil, err
		}
	}

	decode := Decode
	if upright {
		decode = decodeUpright
	}
	img, err := decode(r)
	if err != nil {
		return nil, err
	}
	return shrink(img), nil
}
