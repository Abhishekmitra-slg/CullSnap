package app

import "cullsnap/internal/storage"

// What the window says about the eyes of a face. It is the AI's opinion only:
// nothing is scored, ranked or rejected by it, because laughing and looking down
// read as closed eyes and are often the photos worth keeping.
const (
	eyesMayBeClosed = "closed"
	eyesUnsure      = "unsure"

	// The limits of the blink score were chosen on real photos: above eyesClosedAbove
	// about nine in ten faces had closed or lowered lids, below eyesUnsureFrom most
	// had open eyes, and in between they were mixed.
	eyesClosedAbove = 0.5
	eyesUnsureFrom  = 0.3
)

// eyesVerdict returns eyesMayBeClosed, eyesUnsure, or "" if there is nothing to say.
func eyesVerdict(blink float64) string {
	switch {
	case blink > eyesClosedAbove:
		return eyesMayBeClosed
	case blink >= eyesUnsureFrom, blink == storage.EyeBlinkNotJudged:
		return eyesUnsure
	default:
		return ""
	}
}

// closedEyes counts the faces whose eyes may be closed, as the window says it.
func closedEyes(faces []storage.FaceDetection) (closed int) {
	for i := range faces {
		if eyesVerdict(faces[i].EyeBlink) == eyesMayBeClosed {
			closed++
		}
	}
	return closed
}
