package heic

import (
	"bytes"
	"errors"
	"fmt"
)

// unitSPS is the type of the HEVC unit that holds the picture format (the "sequence
// parameter set", ITU-T H.265, 7.3.2.2).
const unitSPS = 33

func unitType(unit []byte) int {
	if len(unit) == 0 {
		return -1
	}
	return int(unit[0]>>1) & 63
}

// pixelHalfBytes returns how many half bytes a pixel takes once it is decoded, for
// example 3 in the usual format (4:2:0 with 8 bits). HEIF files repeat the format
// outside of the HEVC data, but the decoder does not look at that copy.
func pixelHalfBytes(sps []byte) (int, error) {
	// Photos have a single layer. The format of others is stored in another way.
	if len(sps) < 2 || sps[0]&1 != 0 || sps[1]>>3 != 0 {
		return 0, errors.New("unsupported HEVC layer")
	}
	// A 3 after two zeros only keeps the data from looking like a start code.
	r := &bitReader{data: bytes.ReplaceAll(sps, []byte{0, 0, 3}, []byte{0, 0})}
	r.skip(16 + 4) // unit header, video settings number
	layers := r.bits(3)
	r.skip(1 + 88 + 8) // nesting flag, profile, level
	if layers > 0 {
		flags := r.bits(16) // two for each of up to eight layers
		for i := range layers {
			if flags>>(15-2*i)&1 != 0 {
				r.skip(88)
			}
			if flags>>(14-2*i)&1 != 0 {
				r.skip(8)
			}
		}
	}
	r.number() // settings number
	chroma := r.number()
	if chroma == 3 {
		r.skip(1) // separate planes
	}
	r.number() // width
	r.number() // height
	if r.bits(1) == 1 {
		for range 4 {
			r.number() // borders to cut off
		}
	}
	luma, chromaDepth := r.number()+8, r.number()+8
	if r.failed || chroma > 3 || luma > 16 || chromaDepth > 16 {
		return 0, fmt.Errorf("%w: picture format", errTruncated)
	}
	halfBytes := []int{2, 3, 4, 6}[chroma]
	if max(luma, chromaDepth) > 8 {
		halfBytes *= 2
	}
	return halfBytes, nil
}

// bitReader reads single bits. After a read past the end, failed is set and every
// value is zero.
type bitReader struct {
	data   []byte
	pos    int // in bits
	failed bool
}

func (r *bitReader) skip(n int) {
	if r.pos += n; r.pos > 8*len(r.data) {
		r.failed = true
	}
}

func (r *bitReader) bits(n int) int {
	start := r.pos
	if r.skip(n); r.failed {
		return 0
	}
	value := 0
	for i := start; i < r.pos; i++ {
		value = value<<1 | int(r.data[i/8]>>(7-i%8))&1
	}
	return value
}

// number reads a number of variable length: n zeros, a one, and n more bits.
func (r *bitReader) number() int {
	zeros := 0
	for r.bits(1) == 0 {
		if zeros++; r.failed || zeros > 31 {
			r.failed = true
			return 0
		}
	}
	return 1<<zeros - 1 + r.bits(zeros)
}
