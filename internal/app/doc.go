// Package app holds App, the one object whose exported methods the window calls.
// A method here checks, calls a service and returns. What a feature does belongs
// into a service package of its own, such as exporting or moves. What older
// features still keep here moves out one service at a time.
package app
