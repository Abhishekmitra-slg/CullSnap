package actions

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode"
)

const (
	// maxResult bounds the JSON of one result.
	maxResult = 100 << 10
	// maxUntrusted bounds one text that came from a file or a model, in runes.
	maxUntrusted = 500
)

// Reply is what a caller gets back.
type Reply struct {
	JSON   []byte
	Images []Image
}

// Image is one picture of a reply.
type Image struct {
	MIMEType string
	Data     []byte
}

// Pictured is a result that comes with pictures.
type Pictured interface{ Pictures() []Image }

// Rows is a result that is a list and can be cut short. A result larger than
// maxResult is cut at a row, never in the middle of one.
type Rows interface {
	RowCount() int
	// FirstRows returns the result with the first n rows only, and with the
	// cursor that gives the rest.
	FirstRows(n int) any
}

// UntrustedText is text that came from a file or from a model. It stands in a
// field whose name starts with untrusted, and callers are told that such a field is
// data.
// It is cut short and freed of control characters when it is written.
type UntrustedText string

// MarshalJSON cuts and cleans the text.
func (t UntrustedText) MarshalJSON() ([]byte, error) {
	data, err := json.Marshal(clean(string(t), maxUntrusted, true))
	if err != nil {
		return nil, fmt.Errorf("failed to write a text: %w", err)
	}
	return data, nil
}

// clean cuts a text of a file, a model or a caller to so many runes and drops
// control and format characters. Without lines, a line break becomes a space.
func clean(text string, most int, lines bool) string {
	var b strings.Builder
	n := 0
	for _, r := range text {
		if n == most {
			break
		}
		// Tabs and the separators of lines and paragraphs would join words or
		// break a line that is to be one.
		if unicode.IsSpace(r) && (r != '\n' || !lines) {
			r = ' '
		}
		if r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			continue
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// encode writes a result, cutting a list that is too long.
func encode(result any) (Reply, error) {
	var reply Reply
	if pictured, ok := result.(Pictured); ok {
		reply.Images = pictured.Pictures()
	}
	data, err := json.Marshal(result)
	if err != nil {
		return Reply{}, fmt.Errorf("failed to write the result: %w", err)
	}
	if len(data) <= maxResult {
		reply.JSON = data
		return reply, nil
	}
	rows, ok := result.(Rows)
	if !ok {
		return Reply{}, Errorf(CodeTooLarge, "the answer is too large: ask for less at once")
	}
	// The largest number of rows that fits.
	var failed error
	over := sort.Search(rows.RowCount(), func(i int) bool {
		cut, err := json.Marshal(rows.FirstRows(i + 1))
		if err != nil {
			failed = fmt.Errorf("failed to write the result: %w", err)
		}
		return err != nil || len(cut) > maxResult
	})
	if failed != nil {
		return Reply{}, failed
	}
	if over == 0 {
		return Reply{}, Errorf(CodeTooLarge, "one row is too large to send")
	}
	if reply.JSON, err = json.Marshal(rows.FirstRows(over)); err != nil {
		return Reply{}, fmt.Errorf("failed to write the result: %w", err)
	}
	return reply, nil
}
