package actions

// Every field of a tool's answer names, in its "sees" tag, the line of the setup
// sheet that tells the person the assistant gets it (design-agents.md 13.2). A
// test fails for a field without one. A new line here is a new line there, and
// asks the person again.
const (
	SeesPictures     = "pictures"     // smaller copies of the photos
	SeesPeople       = "people"       // which photos show the same person, without names
	SeesExposure     = "exposure"     // capture time and exposure, and what kind of file it is
	SeesMarks        = "marks"        // your marks
	SeesAI           = "ai"           // the AI's scores and descriptions
	SeesInstructions = "instructions" // your instructions for judging photos
	// SeesNames is on no assistant's sheet: only a program of the person's own is
	// given names, and its consent says so.
	SeesNames   = "names" // names and paths of files
	SeesNothing = "-"     // ids, cursors and the state of CullSnap: nothing of the person's
)

// SetupLines are the values a "sees" tag may have.
func SetupLines() []string {
	return []string{SeesPictures, SeesPeople, SeesExposure, SeesMarks, SeesAI, SeesInstructions, SeesNames, SeesNothing}
}
