// Package xmp reads and changes the star rating inside the bytes of an .xmp file.
//
// The file may have been written by Lightroom, darktable, digiKam or any other
// program, and most of what is in it means nothing to CullSnap. It is therefore
// never parsed into a model and written out again: the XML is only read to find
// where the rating is, and exactly those bytes are replaced. Anything that is not
// fully understood is refused, so that the file stays as it is.
package xmp

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MinRating and MaxRating limit a rating. Some programs write -1 for a rejected
// photo.
const (
	MinRating = -1
	MaxRating = 5
)

const (
	nsRDF = "http://www.w3.org/1999/02/22-rdf-syntax-ns#"
	nsXMP = "http://ns.adobe.com/xap/1.0/"

	// MaxSize is the largest file that is read. Sidecars are far smaller, even
	// with a long edit history.
	MaxSize = 64 << 20

	// maxDepth and maxNamespaces bound the work that a hostile file can cause.
	maxDepth      = 256
	maxNamespaces = 256

	// space is what XML counts as white space.
	space = " \t\r\n"
)

// ErrUnsupported means that the file cannot be changed safely and has to stay as
// it is.
var ErrUnsupported = errors.New("unsupported xmp")

var (
	ratingPattern   = regexp.MustCompile(`^(-1|\+?[0-5])(\.0*)?$`)
	readOnlyPattern = regexp.MustCompile(`(^|\s)end\s*=\s*("r"|'r')`)
)

// span is a range of bytes in the file.
type span struct{ from, to int }

// location says where the rating of a file is, or where one can be added.
type location struct {
	value  string          // the rating as written
	at     span            // the bytes of the value, without quotes or tags
	found  int             // how many ratings the file has
	insert int             // after the name of the first top-level description, or -1
	prefix string          // prefix bound to the XMP namespace there, or ""
	taken  map[string]bool // prefixes that are in use there
}

// element is an open element. Its scope maps each prefix to its namespace.
type element struct {
	prefix, local, namespace string
	scope                    map[string]string
}

type attribute struct {
	prefix, local string
	value         span
}

// Rating returns the rating of the file and whether it has one. It fails with
// ErrUnsupported if the file or its rating is not understood.
func Rating(data []byte) (int, bool, error) {
	loc, err := locate(data)
	if err != nil {
		return 0, false, fmt.Errorf("failed to read the xmp rating: %w", err)
	}
	if loc.found == 0 {
		return 0, false, nil
	}
	rating, err := parseRating(loc.value)
	if err != nil {
		return 0, false, fmt.Errorf("failed to read the xmp rating: %w", err)
	}
	return rating, true, nil
}

// WithRating returns a copy of data in which only the rating differs. A file
// without a rating gets one attribute on its first description. data is not
// changed.
func WithRating(data []byte, rating int) ([]byte, error) {
	if err := checkRange(rating); err != nil {
		return nil, err
	}
	loc, err := locate(data)
	if err != nil {
		return nil, fmt.Errorf("failed to change the xmp rating: %w", err)
	}

	var out []byte
	if loc.found == 1 {
		old, err := parseRating(loc.value)
		if err != nil {
			return nil, fmt.Errorf("failed to change the xmp rating: %w", err)
		}
		if old == rating {
			return bytes.Clone(data), nil
		}
		// Space around the value is not part of it and stays.
		at := loc.at
		at.from += len(loc.value) - len(strings.TrimLeft(loc.value, space))
		at.to -= len(loc.value) - len(strings.TrimRight(loc.value, space))
		out = splice(data, at, strconv.Itoa(rating))
	} else {
		text, prefix := "", loc.prefix
		if prefix == "" {
			prefix = "xmp"
			for i := 1; loc.taken[prefix]; i++ {
				prefix = "xmp" + strconv.Itoa(i)
			}
			text = " xmlns:" + prefix + `="` + nsXMP + `"`
		}
		text += fmt.Sprintf(` %s:Rating="%d"`, prefix, rating)
		out = splice(data, span{loc.insert, loc.insert}, text)
	}

	// Read the result again: a file that does not say what was meant must never
	// reach the disk.
	got, found, err := Rating(out)
	if err != nil {
		return nil, fmt.Errorf("failed to check the changed xmp: %w", err)
	}
	if !found || got != rating {
		return nil, unsupported("the rating is not in the changed file")
	}
	return out, nil
}

// New returns the content of a sidecar that holds nothing but a rating, for a
// photo that has none yet.
func New(rating int) ([]byte, error) {
	if err := checkRange(rating); err != nil {
		return nil, err
	}
	return fmt.Appendf(nil, "<?xpacket begin=\"\ufeff\" id=\"W5M0MpCehiHzreSzNTczkc9d\"?>\n"+
		"<x:xmpmeta xmlns:x=\"adobe:ns:meta/\">\n"+
		" <rdf:RDF xmlns:rdf=\"%s\">\n"+
		"  <rdf:Description rdf:about=\"\"\n"+
		"    xmlns:xmp=\"%s\"\n"+
		"    xmp:Rating=\"%d\"/>\n"+
		" </rdf:RDF>\n"+
		"</x:xmpmeta>\n"+
		"<?xpacket end=\"w\"?>\n", nsRDF, nsXMP, rating), nil
}

func checkRange(rating int) error {
	if rating < MinRating || rating > MaxRating {
		return fmt.Errorf("failed to use rating %d: it must be from %d to %d", rating, MinRating, MaxRating)
	}
	return nil
}

func splice(data []byte, at span, text string) []byte {
	out := make([]byte, 0, len(data)-(at.to-at.from)+len(text))
	out = append(out, data[:at.from]...)
	out = append(out, text...)
	return append(out, data[at.to:]...)
}

func parseRating(value string) (int, error) {
	match := ratingPattern.FindStringSubmatch(strings.Trim(value, space))
	if match == nil {
		return 0, unsupported("rating " + strconv.Quote(value))
	}
	rating, err := strconv.Atoi(match[1])
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrUnsupported, err)
	}
	return rating, nil
}

func unsupported(why string) error { return fmt.Errorf("%w: %s", ErrUnsupported, why) }

// scanner walks the tokens of a file. encoding/xml accepts much that is not well
// formed (tags that do not match, repeated attributes, undeclared prefixes,
// several roots), so those are checked here.
type scanner struct {
	data   []byte
	stack  []element
	loc    location
	roots  int
	rdfs   int
	rating int // depth of the open rating element, or 0
}

// locate reads the whole file and returns where its rating is.
func locate(data []byte) (location, error) {
	if len(data) > MaxSize {
		return location{}, unsupported("too large")
	}
	if !utf8.Valid(data) {
		return location{}, unsupported("not UTF-8")
	}
	d := xml.NewDecoder(bytes.NewReader(data))
	d.CharsetReader = func(charset string, _ io.Reader) (io.Reader, error) {
		return nil, unsupported("encoding " + charset)
	}
	s := scanner{data: data, loc: location{insert: -1}}
	for {
		from := int(d.InputOffset())
		// RawToken keeps the prefixes as written, which the byte positions need.
		token, err := d.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return location{}, fmt.Errorf("%w: %w", ErrUnsupported, err)
		}
		if err := s.read(token, span{from, int(d.InputOffset())}); err != nil {
			return location{}, err
		}
	}
	switch {
	case len(s.stack) != 0:
		return location{}, unsupported("cut off")
	case s.roots != 1 || s.rdfs != 1 || s.loc.insert < 0:
		return location{}, unsupported("not one rdf:RDF with a description")
	case s.loc.found > 1:
		return location{}, unsupported("several ratings")
	}
	return s.loc, nil
}

func (s *scanner) read(token xml.Token, at span) error {
	switch t := token.(type) {
	case xml.Directive:
		return unsupported("document type")
	case xml.ProcInst:
		if t.Target == "xpacket" && readOnlyPattern.Match(t.Inst) {
			return unsupported("marked read-only")
		}
	case xml.Comment:
		if s.rating > 0 {
			return unsupported("comment in the rating")
		}
	case xml.CharData:
		if len(s.stack) == 0 {
			text := []byte(t)
			if at.from == 0 {
				text = bytes.TrimPrefix(text, []byte("\ufeff"))
			}
			if len(bytes.Trim(text, space)) != 0 {
				return unsupported("text outside the root element")
			}
		}
	case xml.StartElement:
		return s.start(t.Name, at)
	case xml.EndElement:
		return s.end(t.Name, at)
	}
	return nil
}

func (s *scanner) start(name xml.Name, at span) error {
	if s.rating > 0 {
		return unsupported("structured rating")
	}
	if len(s.stack) == 0 {
		s.roots++
	}
	if len(s.stack) >= maxDepth {
		return unsupported("nested too deeply")
	}
	// A self-closing tag is followed by an end token that has no bytes of its own.
	nameEnd, attrs, err := attributes(s.data[at.from:at.to], at.from)
	if err != nil {
		return err
	}
	scope, err := s.scope(attrs)
	if err != nil {
		return err
	}
	namespace, declared := scope[name.Space]
	if name.Space != "" && !declared {
		return unsupported("undeclared prefix " + name.Space)
	}
	el := element{name.Space, name.Local, namespace, scope}

	if s.isRDF(1) {
		if el.namespace != nsRDF || el.local != "Description" {
			return unsupported("typed node")
		}
		s.description(nameEnd, scope, attrs)
	}
	if el.namespace == nsRDF && el.local == "RDF" {
		s.rdfs++
	}
	inDescription := s.isRDF(2) && s.stack[len(s.stack)-1].namespace == nsRDF && s.stack[len(s.stack)-1].local == "Description"
	s.stack = append(s.stack, el)

	if inDescription && el.namespace == nsXMP && el.local == "Rating" {
		if s.data[at.to-2] == '/' {
			return unsupported("empty rating")
		}
		if len(attrs) > 0 {
			return unsupported("qualified rating")
		}
		s.loc.found++
		s.loc.at = span{at.to, at.to}
		s.rating = len(s.stack)
	}
	return nil
}

// isRDF says whether the open element that many levels up is rdf:RDF.
func (s *scanner) isRDF(up int) bool {
	i := len(s.stack) - up
	return i >= 0 && s.stack[i].namespace == nsRDF && s.stack[i].local == "RDF"
}

// description notes where a rating can be added and reads a rating that is
// written as an attribute.
func (s *scanner) description(nameEnd int, scope map[string]string, attrs []attribute) {
	if s.loc.insert < 0 {
		s.loc.insert = nameEnd
		s.loc.taken = make(map[string]bool, len(scope))
		for prefix, namespace := range scope {
			s.loc.taken[prefix] = true
			// Any prefix will do; "xmp", else the first by name, keeps it the same every time.
			if namespace == nsXMP && prefix != "" && s.loc.prefix != "xmp" &&
				(prefix == "xmp" || s.loc.prefix == "" || prefix < s.loc.prefix) {
				s.loc.prefix = prefix
			}
		}
	}
	for _, a := range attrs {
		if a.prefix != "" && a.prefix != "xmlns" && scope[a.prefix] == nsXMP && a.local == "Rating" {
			s.loc.found++
			s.loc.at = a.value
			s.loc.value = string(s.data[a.value.from:a.value.to])
		}
	}
}

// scope returns the namespaces that hold inside an element with these attributes,
// and refuses repeated attributes and undeclared prefixes.
func (s *scanner) scope(attrs []attribute) (map[string]string, error) {
	var scope map[string]string
	if len(s.stack) > 0 {
		scope = s.stack[len(s.stack)-1].scope
	}
	seen := make(map[[2]string]bool, len(attrs))
	copied := false
	for _, a := range attrs {
		key := [2]string{a.prefix, a.local}
		if seen[key] {
			return nil, unsupported("repeated attribute " + a.local)
		}
		seen[key] = true

		var prefix string
		switch {
		case a.prefix == "xmlns":
			prefix = a.local
		case a.prefix == "" && a.local == "xmlns":
			prefix = ""
		default:
			continue
		}
		// Most elements declare nothing and share the map of their parent.
		if !copied {
			own := make(map[string]string, len(scope)+1)
			maps.Copy(own, scope)
			scope, copied = own, true
		}
		namespace := string(s.data[a.value.from:a.value.to])
		// Namespaces are compared as written. A character reference or a line
		// break would make another program read a different name, and a rating
		// under it would be missed here and then added a second time.
		if strings.ContainsAny(namespace, "&\t\r\n") {
			return nil, unsupported("escaped namespace")
		}
		if prefix != "" && namespace == "" {
			return nil, unsupported("empty namespace")
		}
		scope[prefix] = namespace
		if len(scope) > maxNamespaces {
			return nil, unsupported("too many namespaces")
		}
	}
	for _, a := range attrs {
		if a.prefix == "" || a.prefix == "xmlns" || a.prefix == "xml" {
			continue
		}
		if _, ok := scope[a.prefix]; !ok {
			return nil, unsupported("undeclared prefix " + a.prefix)
		}
	}
	return scope, nil
}

func (s *scanner) end(name xml.Name, at span) error {
	if len(s.stack) == 0 {
		return unsupported("end tag without a start tag")
	}
	last := s.stack[len(s.stack)-1]
	if last.prefix != name.Space || last.local != name.Local {
		return unsupported("tags do not match")
	}
	if s.rating == len(s.stack) {
		s.loc.at.to = at.from
		s.loc.value = string(s.data[s.loc.at.from:at.from])
		s.rating = 0
	}
	s.stack = s.stack[:len(s.stack)-1]
	return nil
}

// attributes returns where the name of a start tag ends and what attributes it
// has, with positions counted from the start of the file. The tag has been
// accepted by encoding/xml, which does not report positions of attributes.
func attributes(tag []byte, base int) (nameEnd int, attrs []attribute, err error) {
	i := 1
	skip := func(set string) {
		for i < len(tag) && strings.IndexByte(set, tag[i]) >= 0 {
			i++
		}
	}
	until := func(set string) {
		for i < len(tag) && strings.IndexByte(set, tag[i]) < 0 {
			i++
		}
	}
	until(space + "/>")
	nameEnd = base + i
	for {
		skip(space)
		if i >= len(tag) {
			return 0, nil, unsupported("unfinished tag")
		}
		if tag[i] == '/' || tag[i] == '>' {
			return nameEnd, attrs, nil
		}
		start := i
		until(space + "=")
		name := string(tag[start:i])
		skip(space + "=")
		if i >= len(tag) || (tag[i] != '"' && tag[i] != '\'') {
			return 0, nil, unsupported("attribute without quotes")
		}
		quote := tag[i]
		i++
		length := bytes.IndexByte(tag[i:], quote)
		if length < 0 {
			return 0, nil, unsupported("unfinished attribute")
		}
		prefix, local, qualified := strings.Cut(name, ":")
		if !qualified {
			prefix, local = "", name
		} else if prefix == "" || local == "" {
			return 0, nil, unsupported("attribute name " + strconv.Quote(name))
		}
		attrs = append(attrs, attribute{prefix, local, span{base + i, base + i + length}})
		i += length + 1
	}
}
