package pipe

import (
	"encoding/binary"
	"fmt"
	"io"
)

// After the greeting of a command the two sides send frames: one byte for the
// kind, four for the length, then the data. The program sends its input and then
// its end; the app answers with output and ends with the exit code.
const (
	FrameInput byte = iota + 1
	FrameEnd
	FrameOutput
	FrameError
	FrameFile // two bytes for the length of the name, the name, the content
	FrameExit // one byte, the exit code
)

const (
	// MaxInput bounds what a command reads from its standard input.
	MaxInput = 1 << 20
	// MaxFrame bounds one frame: a picture is the largest thing sent.
	MaxFrame = 32 << 20
)

// WriteFrame sends one frame.
func WriteFrame(w io.Writer, kind byte, data []byte) error {
	if len(data) > MaxFrame {
		return fmt.Errorf("a frame of %d bytes is too large", len(data))
	}
	frame := make([]byte, 5, 5+len(data))
	frame[0] = kind
	binary.BigEndian.PutUint32(frame[1:], uint32(len(data)))
	if _, err := w.Write(append(frame, data...)); err != nil {
		return fmt.Errorf("failed to send a frame: %w", err)
	}
	return nil
}

// ReadFrame reads one frame of at most limit bytes. The memory is set aside
// before anything else of the frame is judged, so the limit is the reader's.
func ReadFrame(r io.Reader, limit int) (kind byte, data []byte, err error) {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, fmt.Errorf("failed to read a frame: %w", err)
	}
	size := binary.BigEndian.Uint32(head[1:])
	if size > uint32(limit) {
		return 0, nil, fmt.Errorf("a frame of %d bytes is too large", size)
	}
	data = make([]byte, size)
	if _, err := io.ReadFull(r, data); err != nil {
		return 0, nil, fmt.Errorf("failed to read a frame: %w", err)
	}
	return head[0], data, nil
}

// FileFrame is the data of a FrameFile.
func FileFrame(name string, content []byte) []byte {
	data := binary.BigEndian.AppendUint16(nil, uint16(len(name)))
	return append(append(data, name...), content...)
}
