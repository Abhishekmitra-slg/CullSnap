package actions

import "fmt"

// Code names a kind of failure, so that a program can act on it.
type Code string

// The codes.
const (
	CodeInvalid      Code = "invalid_arguments"
	CodeUnknownID    Code = "unknown_id"
	CodeFolderNeeded Code = "folder_needed"
	CodeFolderSlow   Code = "folder_slow" // its drive does not answer
	CodeRefused      Code = "refused"
	CodeBusy         Code = "busy"
	CodeLimit        Code = "limit" // of what may be done in a turn or a day
	CodeTooLarge     Code = "too_large"
	CodeFailed       Code = "failed"
)

// Error is a failure whose text may be given to the caller. A handler returns
// one to say what the caller can do; any other error stays in the log, because
// it may name paths.
type Error struct {
	Code    Code
	Message string
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Message }

// Errorf makes an *Error.
func Errorf(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}
