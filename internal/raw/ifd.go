package raw

import (
	"cullsnap/internal/logger"
	"encoding/binary"
	"io"
)

// ifdEntry is one 12-byte entry of an IFD.
type ifdEntry struct {
	count uint32
	value uint32 // the value itself, or the offset of data longer than 4 bytes
}

// lookupIFD returns the wanted entries of the IFD at offset.
func lookupIFD(r io.ReaderAt, bo binary.ByteOrder, offset, fileSize int64, wanted ...uint16) map[uint16]ifdEntry {
	found := make(map[uint16]ifdEntry, len(wanted))

	var countBuf [2]byte
	if offset <= 0 || offset+2 > fileSize {
		return found
	}
	if _, err := r.ReadAt(countBuf[:], offset); err != nil {
		logger.Log.Debug("tiff: cannot read IFD", "offset", offset, "error", err)
		return found
	}
	size := int64(bo.Uint16(countBuf[:])) * 12
	if offset+2+size > fileSize {
		return found
	}
	buf := make([]byte, size)
	if _, err := r.ReadAt(buf, offset+2); err != nil {
		logger.Log.Debug("tiff: cannot read IFD entries", "offset", offset, "error", err)
		return found
	}

	for i := 0; i < len(buf); i += 12 {
		tag := bo.Uint16(buf[i : i+2])
		for _, w := range wanted {
			if tag == w {
				found[tag] = ifdEntry{count: bo.Uint32(buf[i+4 : i+8]), value: bo.Uint32(buf[i+8 : i+12])}
			}
		}
	}
	return found
}
