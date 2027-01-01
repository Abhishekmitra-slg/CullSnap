// Package agentdocs keeps the files that tell AI agents how to work on CullSnap
// (AGENTS.md, CLAUDE.md, GEMINI.md and .agents) in step with the code. It writes
// what follows from the code, such as the map of the packages, and finds what
// names a file, command or identifier that is gone. A test runs both, so the
// required checks of a pull request fail on a file that fell behind.
//
// It can't tell whether a sentence is true. That takes a reader.
package agentdocs

//go:generate go run ../../tools/agentdocs
