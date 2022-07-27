package flycontext

import (
	"errors"
	"fmt"
	"runtime/debug"
	"sync"

	"github.com/rs/zerolog"
)

// ErrorClassifier is a function type for functions that receive an error value,
// and checks whether that error corresponds to a specific predefined code.
// If so, it should return a level for the error, and a true value. If not, it
// should return a false value.
type ErrorClassifier func(err error) (ErrorLevel, bool)

// Error represents a single error that occurred during the flow execution.
// Every error has a level (indicating its severity), a code, a text message,
// and usually a wrapped error. The wrapped error can be extracted by calling
// the `Unwrap` method. The `errors.Is` and `errors.As` functions will
// work on any Error object.
type Error struct {
	// Level represents the severity level of the error
	Level ErrorLevel

	// Code is the error's code
	Code string

	// Stack is a stack trace taken by "runtime/debug.Stack()" at the error's
	// point of occurrence. It is only collected for errors of level Stop or
	// Exit.
	Stack []byte

	annotations map[string]interface{}
	logger      zerolog.Logger
	msg         string
	wrapped     error
}

// NewError creates a new Error object with the provided level and code. A
// logger must also be provided. This should probably not be called directly,
// and is used internally.
func NewError(level ErrorLevel, code string, logger zerolog.Logger) *Error {
	err := &Error{
		Level:  level,
		Code:   code,
		logger: logger,
	}

	if level >= ErrorLevelStop {
		err.Stack = debug.Stack()
	}

	return err
}

// Annotate annotates the error object with a key-value pair. Key must be a
// string, but values can be anything. When logged, this annotation will be
// included.
func (err *Error) Annotate(key string, value interface{}) *Error {
	if err.annotations == nil {
		err.annotations = make(map[string]interface{})
	}

	err.annotations[key] = value

	return err
}

// Err marks the error as wrapping an underlying error, and adds it to the
// error's annotations map.
func (err *Error) Err(wrappedErr error) *Error {
	// Generally speaking, flycontext errors are only meant to wrap non-flycontext
	// errors, but it's easy to get lost in codepaths and wrap such errors
	// anyway. Before we wrap the provided error, we will check whether it is
	// a flycontext.Error object, and if it is, we will use its wrapped error
	// instead. If it doesn't have a wrapped error, we will convert it into a
	// simple error.
	var flyErr *Error
	if errors.As(wrappedErr, &flyErr) {
		if flyErr.wrapped != nil {
			err.wrapped = flyErr.wrapped
			return err
		}

		err.wrapped = errors.New(flyErr.msg)
		return err
	}

	err.wrapped = wrappedErr
	return err
}

// Msg sets the text message of the error, and writes the error to the log. It
// is usually the last method called when creating error objects.
func (err *Error) Msg(msg string) *Error {
	err.msg = msg

	var logLevel zerolog.Level
	switch err.Level {
	case ErrorLevelStop:
		logLevel = zerolog.ErrorLevel
	case ErrorLevelExit:
		logLevel = zerolog.FatalLevel
	case ErrorLevelWarn:
		logLevel = zerolog.WarnLevel
	default:
		logLevel = zerolog.NoLevel
	}

	if logLevel < zerolog.NoLevel {
		event := NewLogEvent(err.logger, logLevel)
		for key, value := range err.annotations {
			event.Annotate(key, value)
		}
		if err.wrapped != nil {
			event.Err(err.wrapped)
		}

		event.Msg(err.msg)
	}

	return err
}

// Msgf is the same as Msg, but creates the message from a format string and a
// list of zero or more arguments, as in fmt.Sprintf et al.
func (err *Error) Msgf(format string, args ...interface{}) *Error {
	return err.Msg(fmt.Sprintf(format, args...))
}

// Error implements the `error` interface, by returning a string representation
// of the error. If the object wraps another error, the message is in the format
// "<err.msg>: <err.wrapped>", otherwise it is simply "<err.msg>".
func (err *Error) Error() string {
	if err == nil {
		return ""
	}
	if err.wrapped == nil {
		return fmt.Sprintf("[%s] %s", err.Code, err.msg)
	}

	return fmt.Sprintf("[%s] %s: %s", err.Code, err.msg, err.wrapped)
}

// Unwrap returns the underlying error that was wrapped by this error. It is
// used by Go when calling `errors.Is` and `errors.As`.
func (err *Error) Unwrap() error {
	if err == nil {
		return nil
	}
	return err.wrapped
}

// ErrorList is a struct type for the collection of Error objects.
type ErrorList struct {
	errors []*Error
	lock   sync.Mutex
}

// NewErrorList creates a new list of errors.
func NewErrorList() *ErrorList {
	return new(ErrorList)
}

// Append appends a new Error to the list.
func (list *ErrorList) Append(err *Error) {
	list.lock.Lock()
	list.errors = append(list.errors, err)
	list.lock.Unlock()
}

// Len returns the number of errors in the list.
func (list *ErrorList) Len() int {
	if list == nil {
		return 0
	}
	return len(list.errors)
}

func (list *ErrorList) FirstError() *Error {
	if list == nil || list.Len() == 0 {
		return nil
	}

	return list.errors[0]
}

func (list *ErrorList) LastError() *Error {
	if list == nil || list.Len() == 0 {
		return nil
	}

	return list.errors[list.Len()-1]
}

// Error implements the error interface. Currently it simply calls the Error
// method of the last error in the list.
func (list *ErrorList) Error() string {
	return list.LastError().Error()
}

// Unwrap returns the error that the _last_ error in the list wraps.
func (list *ErrorList) Unwrap() error {
	return list.LastError().Unwrap()
}

// ErrorIterationFunc is a function used to iterate over error lists. It
// receives the index of the error in the list, and the error object itself.
// It should return a boolean value indicating whether the iteration should
// continue.
type ErrorIterationFunc func(index int, err *Error) bool

// Iterate receives an iteration function (ErrorIterationFunc) and calls it for
// each error in the list. If the iteration function returns false for one of
// the errors, iteration will exit prematurely.
func (list *ErrorList) Iterate(fn ErrorIterationFunc) {
	if list.Len() == 0 {
		return
	}

	for i, err := range list.errors {
		if fn(i, err) {
			continue
		}
		break
	}
}
