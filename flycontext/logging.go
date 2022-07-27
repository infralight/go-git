package flycontext

import (
	"fmt"
	"github.com/rs/zerolog"
	"io"
	"os"
)

func createLogger(mode ExecutionMode) zerolog.Logger {
	output, minLevel := GetModeOutputAndLevel(mode)
	return zerolog.New(output).Level(minLevel)
}

// GetModeOutputAndLevel gets the mode log level and output buffer.
func GetModeOutputAndLevel(mode ExecutionMode) (io.Writer, zerolog.Level) {
	var output io.Writer

	var minLevel zerolog.Level

	switch mode {
	case ExecutionModeDev:
		output = zerolog.ConsoleWriter{Out: os.Stderr}
		minLevel = zerolog.DebugLevel
	case ExecutionModeUnitTest:
		output = io.Discard
		minLevel = zerolog.DebugLevel
	case ExecutionModeProd:
		output = os.Stderr
		minLevel = zerolog.InfoLevel
	default:
		fmt.Fprintf(os.Stderr, "Unexpected execution mode %v", mode)
		os.Exit(1)
	}

	return output, minLevel
}

// LogEvent wraps zerolog.Event.
type LogEvent struct {
	*zerolog.Event
}

// NewLogEvent creates a new log event on a specific zerolog.Logger instance,
// and with the provided level.
func NewLogEvent(logger zerolog.Logger, level zerolog.Level) *LogEvent {
	return &LogEvent{Event: logger.WithLevel(level)}
}

// Annotate adds an annotation to the log event. It simply calls zerolog.Event's
// Interface method in order to accept values of any type.
func (e *LogEvent) Annotate(key string, value interface{}) *LogEvent {
	e.Event = e.Event.Interface(key, value)

	return e
}

// Msg sets the log message.
func (e *LogEvent) Msg(msg string) {
	e.Event.Msg(msg)
}

// Msgf is the same as Msg, but builds the message from a format string, and a
// list of zero or more arguments, as in fmt.Sprintf et al.
func (e *LogEvent) Msgf(format string, args ...interface{}) {
	e.Event.Msgf(format, args...)
}

// Debug creates a new DEBUG-level log event. It provides the same interface as
// for error creation, but only logs, nothing is added to the error list.
func (ctx *Context) Debug() *LogEvent {
	return NewLogEvent(ctx.logger, zerolog.DebugLevel)
}

// Info creates a new INFO-level log event. It provides the same interface as
// for error creation, but only logs, nothing is added to the error list.
func (ctx *Context) Info() *LogEvent {
	return NewLogEvent(ctx.logger, zerolog.InfoLevel)
}

// AddLoggerOutput duplicates the current logger and sets w as the
// logger's output with the output of GetModeOutputAndLevel. All log
// messages written by the context object from that point on will
// be written to the given output.
func (ctx *Context) AddLoggerOutput(mode ExecutionMode, w io.Writer) *Context {
	output, minLevel := GetModeOutputAndLevel(mode)
	ctx.logger = ctx.logger.Output(io.MultiWriter(w, output)).Level(minLevel)

	return ctx
}
