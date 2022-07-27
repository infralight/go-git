package flycontext

// ErrorLevel is used as an indicator for the level (or severity) of an error
// collected during processing.
type ErrorLevel uint8

const (
	// ErrorLevelIgnore represents an error that we have decided to completely
	// ignore from a business logic perspective. It should rarely be used, but
	// is included for purposes of conciseness, i.e. to make it clear to people
	// reading the code that the error is being ignored on purposes. Ignored
	// errors do not affect the execution of the flow at all, and are not logged
	// unless the flow later aborts (due to a Stop or Exit error), in which case
	// they will be logged for purposes of debugging.
	ErrorLevelIgnore ErrorLevel = iota + 1

	// ErrorLevelWarn represents an error that is not fatal to the processing
	// of the flow. Such errors are collected at the end of the flow and sent
	// to the customer for examination.
	ErrorLevelWarn

	// ErrorLevelStop represents a logical error that is fatal to the individual
	// flow. The processing of the flow will abort, but the OS process will
	// continue running.
	ErrorLevelStop

	// ErrorLevelExit represents an error that is fatal to the entire OS process
	// i.e. the process itself cannot continue and must exit. It should only be
	// used in severe cases, usually related to fatal hardware or network issues.
	// Logical errors that are fatal for the processing of a specific account
	// should use ErrorLevelStop instead.
	ErrorLevelExit
)
