package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// field is one field of an answer; an answer keeps the order of its fields.
type field struct {
	name  string
	value any // string, json.Number, bool, nil, []any or []field
}

func decode(data []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	return value(d)
}

func value(d *json.Decoder) (any, error) {
	token, err := d.Token()
	if err != nil {
		return nil, fmt.Errorf("failed to read the answer: %w", err)
	}
	opening, ok := token.(json.Delim)
	if !ok {
		return token, nil
	}
	list, object := []any{}, []field{}
	for d.More() {
		var name any
		if opening == '{' {
			if name, err = d.Token(); err != nil {
				return nil, fmt.Errorf("failed to read the answer: %w", err)
			}
		}
		next, err := value(d)
		if err != nil {
			return nil, err
		}
		if opening == '{' {
			key, ok := name.(string)
			if !ok {
				return nil, errors.New("failed to read the answer: a field has no name")
			}
			object = append(object, field{key, next})
		} else {
			list = append(list, next)
		}
	}
	if _, err := d.Token(); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("failed to read the answer: %w", err)
	}
	if opening == '{' {
		return object, nil
	}
	return list, nil
}

// safe takes out of a text what could write to a terminal or reorder it: a name
// of a file is anybody's words.
func safe(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, text)
}

// escaped is JSON for a terminal: JSON itself lets some control characters
// through, which are written as escapes here and stay the same text.
func escaped(data []byte) []byte {
	var out bytes.Buffer
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		if r >= 0x7f && r <= 0xffff && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			_, _ = fmt.Fprintf(&out, `\u%04x`, r)
		} else {
			out.Write(data[:size])
		}
		data = data[size:]
	}
	return out.Bytes()
}

func cell(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return safe(v)
	case []any:
		parts := make([]string, len(v))
		for i := range v {
			parts[i] = cell(v[i])
		}
		return strings.Join(parts, ", ")
	case []field:
		parts := make([]string, len(v))
		for i, f := range v {
			parts[i] = safe(f.name) + "=" + cell(f.value)
		}
		return strings.Join(parts, " ")
	default:
		return safe(fmt.Sprint(v))
	}
}

// rows returns v as the rows of a table, if it is a list of objects.
func rows(v any) ([][]field, bool) {
	list, ok := v.([]any)
	if !ok || len(list) == 0 {
		return nil, false
	}
	all := make([][]field, len(list))
	for i := range list {
		if all[i], ok = list[i].([]field); !ok {
			return nil, false
		}
	}
	return all, true
}

// text writes an answer for a person: its lists as tables, then the rest.
func text(data []byte) (string, error) {
	answer, err := decode(data)
	if err != nil {
		return "", err
	}
	fields, ok := answer.([]field)
	if !ok {
		return cell(answer) + "\n", nil
	}
	var tables, rest strings.Builder
	for _, f := range fields {
		if all, ok := rows(f.value); ok {
			table(&tables, all)
		} else {
			_, _ = fmt.Fprintf(&rest, "%s: %s\n", safe(f.name), cell(f.value))
		}
	}
	return tables.String() + rest.String(), nil
}

func table(b *strings.Builder, all [][]field) {
	var columns []string
	for _, row := range all {
		for _, f := range row {
			if !slices.Contains(columns, f.name) {
				columns = append(columns, f.name)
			}
		}
	}
	lines := make([][]string, len(all)+1)
	widths := make([]int, len(columns))
	for i := range lines {
		lines[i] = make([]string, len(columns))
		for c, name := range columns {
			if i == 0 {
				lines[i][c] = safe(name)
			} else if at := slices.IndexFunc(all[i-1], func(f field) bool { return f.name == name }); at >= 0 {
				lines[i][c] = cell(all[i-1][at].value)
			}
			widths[c] = max(widths[c], utf8.RuneCountInString(lines[i][c]))
		}
	}
	for _, line := range lines {
		var row strings.Builder
		for c, value := range line {
			row.WriteString(value)
			row.WriteString(strings.Repeat(" ", widths[c]-utf8.RuneCountInString(value)+2))
		}
		b.WriteString(strings.TrimRight(row.String(), " ") + "\n")
	}
}

// cut shortens every line to the terminal's width.
func cut(all string, width int) string {
	if width <= 0 {
		return all
	}
	var b strings.Builder
	for line := range strings.Lines(all) {
		line = strings.TrimSuffix(line, "\n")
		if runes := []rune(line); len(runes) > width {
			line = string(runes[:width-1]) + "…"
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}
