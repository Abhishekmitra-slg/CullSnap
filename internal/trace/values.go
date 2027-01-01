package trace

import (
	"fmt"
	"strings"
)

// The values of the history are made here and nowhere else, as key=value pairs
// or fixed words. They never hold text of a model, so that the record can't
// carry what a model or a program wrote.

// What names the kind of result that a cleared line is about.
type What string

// The kinds of result that can be deleted.
const (
	WhatScores      What = "scores"
	WhatFaces       What = "faces"
	WhatDescription What = "description"
	WhatRanking     What = "ranking"
	WhatMarks       What = "marks"
)

// Why says why a result was deleted.
type Why string

// The reasons for deleting a result.
const (
	WhyAsked       Why = "asked"        // the person asked for it
	WhyFileChanged Why = "file_changed" // the result is about the file as it was
	WhyPhotoGone   Why = "photo_gone"   // the file is not there any more
	WhyOutdated    Why = "outdated"     // what it compared is not the same any more
)

// ScoredValue is the value of a scored line.
func ScoredValue(sharpness, aesthetic float64) string {
	return fmt.Sprintf("sharpness=%.2f aesthetic=%.2f", sharpness, aesthetic)
}

// FacesValue is the value of a faces line.
func FacesValue(faces, closed int) string {
	return fmt.Sprintf("faces=%d closed=%d", faces, closed)
}

// DescribedValue is the value of a described line.
func DescribedValue(aesthetic, composition float64) string {
	return fmt.Sprintf("aesthetic=%.1f composition=%.1f", aesthetic, composition)
}

// CopiedValue marks a description that came from the other file of a shot.
const CopiedValue = "copied=1"

// RankedValue is the value of a ranked line.
func RankedValue(rank, of int) string {
	return fmt.Sprintf("rank=%d of=%d", rank, of)
}

// ClearedValue is the value of a cleared line.
func ClearedValue(what What, why Why) string {
	return "what=" + string(what) + " why=" + string(why)
}

// PeopleValue is the value of a line about people. The name is the person's own
// text and comes last, so that it may hold spaces and "=".
func PeopleValue(change, name string) string {
	return change + "=" + strings.ReplaceAll(name, "\n", " ")
}

// FoundValue is the value of the line that grouping faces writes.
func FoundValue(people int) string {
	return fmt.Sprintf("found=%d", people)
}
