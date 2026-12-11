// Package projecterror carries error codes shared by Compose commands.
package projecterror

// Kind identifies the operation stage that failed.
type Kind string

const (
	InvalidArguments Kind = "invalid_arguments"
	InvalidCompose   Kind = "invalid_compose"
)

// Error preserves the original message and cause for callers.
type Error struct {
	Kind Kind
	Err  error
}

func (e *Error) Error() string { return e.Err.Error() }

func (e *Error) Unwrap() error { return e.Err }
