// Package api defines the transport-agnostic contract between the encrypted
// HTTP server and the application layer. The server owns envelopes and sessions
// and delegates decrypted actions to a Dispatcher.
package api

// Error is an application-level error returned inside the encrypted body.
type Error struct {
	Msg    string
	Status int
	Code   string // machine-readable (e.g. "conflict")
}

func (e *Error) Error() string { return e.Msg }

// Caller describes the session invoking an action.
type Caller struct {
	Username string
	ReadOnly bool
}

// Dispatcher routes a decrypted action to the application layer.
type Dispatcher interface {
	Dispatch(action string, raw []byte, c Caller) (any, error)
}
