package xmp

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	head    = "\ufeff<?xpacket begin=\"\ufeff\" id=\"W5M0MpCehiHzreSzNTczkc9d\"?>\r\n"
	xmpNS   = ` xmlns:xmp="http://ns.adobe.com/xap/1.0/"`
	rdfOpen = `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">`
)

// doc returns a sidecar with these attributes and this content on its description.
func doc(attrs, body string) string {
	return head + rdfOpen + `<rdf:Description rdf:about=""` + attrs + `>` + body +
		`</rdf:Description></rdf:RDF></x:xmpmeta><?xpacket end="w"?>   `
}

func TestWithRatingReplacesOnlyTheRating(t *testing.T) {
	other := ` xmlns:xap="http://ns.adobe.com/xap/1.0/"`
	nested := `<s:H><rdf:Seq><rdf:li><rdf:Description xmp:Rating="1"/></rdf:li></rdf:Seq></s:H>`
	for name, c := range map[string]struct{ in, want string }{
		"attribute":     {doc(xmpNS+` xmp:Rating="2" a="&gt;'"`, "<!-- keep -->"), doc(xmpNS+` xmp:Rating="4" a="&gt;'"`, "<!-- keep -->")},
		"single quotes": {doc(xmpNS+` xmp:Rating = '2'`, ""), doc(xmpNS+` xmp:Rating = '4'`, "")},
		"element":       {doc(xmpNS, "<xmp:Rating>2</xmp:Rating>"), doc(xmpNS, "<xmp:Rating>4</xmp:Rating>")},
		"other prefix":  {doc(other+` xap:Rating="-1"`, ""), doc(other+` xap:Rating="4"`, "")},
		"nested rating stays": {
			doc(xmpNS+` xmlns:s="urn:s" xmp:Rating="2"`, nested),
			doc(xmpNS+` xmlns:s="urn:s" xmp:Rating="4"`, nested),
		},
		"space around an attribute value": {doc(xmpNS+` xmp:Rating=" 2 "`, ""), doc(xmpNS+` xmp:Rating=" 4 "`, "")},
		"space around an element value": {
			doc(xmpNS, "<xmp:Rating>\r\n  2\r\n</xmp:Rating>"),
			doc(xmpNS, "<xmp:Rating>\r\n  4\r\n</xmp:Rating>"),
		},
		"same value written differently stays": {doc(xmpNS+` xmp:Rating="4.0"`, ""), doc(xmpNS+` xmp:Rating="4.0"`, "")},
	} {
		t.Run(name, func(t *testing.T) {
			in := []byte(c.in)
			out, err := WithRating(in, 4)
			require.NoError(t, err)
			assert.Equal(t, c.want, string(out))
			assert.Equal(t, c.in, string(in), "the input must not change")
		})
	}
}

func TestWithRatingAddsAMissingRating(t *testing.T) {
	const declared = ` xmlns:xmp="http://ns.adobe.com/xap/1.0/"`
	for name, c := range map[string]struct{ in, added string }{
		"prefix is there":  {doc(xmpNS, "é"), ` xmp:Rating="4"`},
		"no prefix":        {doc("", ""), declared + ` xmp:Rating="4"`},
		"prefix is taken":  {doc(` xmlns:xmp="urn:other" xmp:Rating="9"`, ""), ` xmlns:xmp1="http://ns.adobe.com/xap/1.0/" xmp1:Rating="4"`},
		"default only":     {doc(` xmlns="http://ns.adobe.com/xap/1.0/"`, ""), declared + ` xmp:Rating="4"`},
		"two other names":  {doc(` xmlns:b="http://ns.adobe.com/xap/1.0/" xmlns:a="http://ns.adobe.com/xap/1.0/"`, ""), ` a:Rating="4"`},
		"self-closing tag": {head + rdfOpen + `<rdf:Description/></rdf:RDF></x:xmpmeta>`, declared + ` xmp:Rating="4"`},
	} {
		t.Run(name, func(t *testing.T) {
			_, found, err := Rating([]byte(c.in))
			require.NoError(t, err)
			require.False(t, found)

			out, err := WithRating([]byte(c.in), 4)
			require.NoError(t, err)
			at := strings.Index(c.in, "<rdf:Description") + len("<rdf:Description")
			assert.Equal(t, c.in[:at]+c.added+c.in[at:], string(out))
		})
	}
}

func TestRefused(t *testing.T) {
	good := doc(xmpNS+` xmp:Rating="2"`, "")
	manyNamespaces := strings.Builder{}
	for i := range maxNamespaces {
		manyNamespaces.WriteString(" xmlns:n" + strconv.Itoa(i) + `="urn:n"`)
	}
	for name, in := range map[string]string{
		"empty":                   "",
		"cut off":                 good[:len(good)-60],
		"not xml":                 "hello",
		"no rdf":                  "<a></a>",
		"two ratings":             doc(xmpNS+` xmp:Rating="2"`, "<xmp:Rating>3</xmp:Rating>"),
		"repeated attribute":      doc(xmpNS+` a="1" a="2"`, ""),
		"repeated rating":         doc(xmpNS+` xmp:Rating="2" xmp:Rating="3"`, ""),
		"document type":           `<!DOCTYPE a [<!ENTITY b "c">]>` + good,
		"not a number":            doc(xmpNS+` xmp:Rating="five"`, ""),
		"too high":                doc(xmpNS+` xmp:Rating="6"`, ""),
		"fraction":                doc(xmpNS+` xmp:Rating="2.5"`, ""),
		"exponent":                doc(xmpNS+` xmp:Rating="1e0"`, ""),
		"escaped digit":           doc(xmpNS+` xmp:Rating="&#51;"`, ""),
		"utf-16":                  string([]byte{0xff, 0xfe, '<', 0}),
		"latin-1":                 `<?xml version="1.0" encoding="iso-8859-1"?>` + good[3:],
		"structured rating":       doc(xmpNS, `<xmp:Rating><rdf:value>3</rdf:value></xmp:Rating>`),
		"qualified rating":        doc(xmpNS, `<xmp:Rating rdf:parseType="Resource"></xmp:Rating>`),
		"empty rating element":    doc(xmpNS, `<xmp:Rating/>`),
		"comment in rating":       doc(xmpNS, `<xmp:Rating>2<!-- why --></xmp:Rating>`),
		"read-only packet":        strings.Replace(good, `end="w"`, `end="r"`, 1),
		"read-only, spaced":       strings.Replace(good, `end="w"`, `end = 'r'`, 1),
		"tags do not match":       doc("", "<rdf:a></rdf:b>"),
		"other prefix closes":     doc(` xmlns:a="urn:a" xmlns:b="urn:a"`, "<a:x></b:x>"),
		"undeclared element":      doc("", "<q:a/>"),
		"undeclared attribute":    doc(` xmp:Label="Red"`, ""),
		"empty namespace":         doc(` xmlns:q=""`, ""),
		"escaped namespace":       doc(` xmlns:a="http://ns.adobe.com/xap/1.&#48;/" a:Rating="2"`, ""),
		"entity in namespace":     doc(` xmlns:q="urn:a&amp;b"`, ""),
		"tab in namespace":        doc(" xmlns:q=\"urn:a\tb\"", ""),
		"line break in namespace": doc(" xmlns:q=\"urn:a\r\nb\"", ""),
		"second root":             good + "<a/>",
		"text after the root":     good + "x",
		"end tag only":            good + "</a>",
		"typed node":              head + rdfOpen + `<rdf:Seq/></rdf:RDF></x:xmpmeta>`,
		"two rdf elements":        doc("", `<rdf:RDF></rdf:RDF>`),
		"nested too deeply":       doc("", strings.Repeat("<rdf:a>", maxDepth)+strings.Repeat("</rdf:a>", maxDepth)),
		"too many namespaces":     doc(manyNamespaces.String(), ""),
		"colon at the start":      doc(` :a="1"`, ""),
	} {
		t.Run(name, func(t *testing.T) {
			out, err := WithRating([]byte(in), 4)
			require.ErrorIs(t, err, ErrUnsupported)
			assert.Nil(t, out)
		})
	}
}

func TestTooLarge(t *testing.T) {
	_, _, err := Rating(bytes.Repeat([]byte(" "), MaxSize+1))
	assert.ErrorIs(t, err, ErrUnsupported)
}

func TestRatingValues(t *testing.T) {
	for _, c := range []struct {
		written string
		want    int
	}{{"-1", -1}, {"0", 0}, {"5", 5}, {"+3", 3}, {"3.0", 3}, {" 2 ", 2}} {
		got, found, err := Rating([]byte(doc(xmpNS+` xmp:Rating="`+c.written+`"`, "")))
		require.NoError(t, err, c.written)
		assert.True(t, found, c.written)
		assert.Equal(t, c.want, got, c.written)
	}
}

func TestRatingOutOfRange(t *testing.T) {
	for _, rating := range []int{MinRating - 1, MaxRating + 1} {
		_, err := WithRating([]byte(doc("", "")), rating)
		require.Error(t, err)
		assert.False(t, errors.Is(err, ErrUnsupported), "the file is not the problem")

		_, err = New(rating)
		assert.Error(t, err)
	}
}

func TestNew(t *testing.T) {
	for rating := MinRating; rating <= MaxRating; rating++ {
		data, err := New(rating)
		require.NoError(t, err)

		got, found, err := Rating(data)
		require.NoError(t, err)
		assert.True(t, found)
		assert.Equal(t, rating, got)
	}
}

// Sidecars written by Lightroom and digiKam have no rating, the one from Adobe
// Camera Raw has one; see testdata/NOTICE.
var realSidecars = []string{"lightroom.xmp", "camera-raw.xmp", "digikam.xmp"}

// Real sidecars keep every byte but the rating.
func TestRealSidecars(t *testing.T) {
	for _, name := range realSidecars {
		t.Run(name, func(t *testing.T) {
			in, err := os.ReadFile(filepath.Join("testdata", name))
			require.NoError(t, err)

			out, err := WithRating(in, 5)
			require.NoError(t, err)
			got, found, err := Rating(out)
			require.NoError(t, err)
			require.True(t, found)
			assert.Equal(t, 5, got)
			requireOnlyRatingChanged(t, in, out)
		})
	}
}

// requireOnlyRatingChanged fails unless out is in with a new value for its
// rating, or with a rating added.
func requireOnlyRatingChanged(t *testing.T, in, out []byte) {
	t.Helper()
	before, err := locate(in)
	require.NoError(t, err)
	after, err := locate(out)
	require.NoError(t, err)

	if before.found == 1 {
		require.Equal(t, string(in[:before.at.from]), string(out[:after.at.from]))
		require.Equal(t, string(in[before.at.to:]), string(out[after.at.to:]))
		return
	}
	added := len(out) - len(in)
	require.Positive(t, added)
	require.LessOrEqual(t, added, 100)
	require.Equal(t, string(in[:before.insert]), string(out[:before.insert]))
	require.Equal(t, string(in[before.insert:]), string(out[before.insert+added:]))
}

func FuzzWithRating(f *testing.F) {
	f.Add([]byte(doc(xmpNS+` xmp:Rating="2"`, "")))
	f.Add([]byte(doc("", "")))
	f.Add([]byte(doc(xmpNS, "<xmp:Rating>2</xmp:Rating>")))
	for _, name := range realSidecars {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		require.NoError(f, err)
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, in []byte) {
		out, err := WithRating(in, 3)
		if err != nil {
			return
		}
		got, found, err := Rating(out)
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, 3, got)
		requireOnlyRatingChanged(t, in, out)

		again, err := WithRating(out, 3)
		require.NoError(t, err)
		require.Equal(t, out, again)
	})
}
