// Package flycontext implements a generic type that is meant to provide context
// for the execution of business logic "flows", including the ability to write
// log messages, collect errors and diagnostic data, and appropriately recover
// from unexpected panics. Usage of this library ensures different Firefly
// business logics have a common baseline.
//
// The package's main export is an object called Context. This object implements
// both the standard library's context.Context interface, and the error
// interface. This means a flycontext.Context object provides facilities to
// cancel/timeout flow executions, and error inspection, such as with the
// errors.Is and errors.As functions of the standard library.
//
// Consumers are meant to create a new Context object at the flow's earliest
// entrypoint, and pass it through all the flow's codepoints as the first
// parameter.
//
// Context objects are also factories for registration of error codes, such that
// errors encountered during flow execution can be acted upon based on predefined
// codes (for example, the Firefly UI may display error codes and potentially
// respond to them in different ways).
//
// Errors created through this library always have a level. Levels are Ignore,
// Warn, Stop and Exit. The naming is semantic: Ignore errors are ignored _for
// the moment_, until proper knowledge of how to handle them is introduced.
// Warn errors are intentionally ignored since the code can recover from them.
// Stop errors cannot be ignored and must be returned immediately (unless error
// aggregation is used). Exit errors are meant to be used when the entire
// process cannot continue and must exit, and therefore they panic.
//
// Errors can also be automatically classified, meaning their level and code are
// calculated automatically based on predefined rules.
//
// The context object is also used as a logger. It wraps a zerolog.Logger object,
// and includes an API to log DEBUG and INFO log messages, with a simpler
// interface than that provided by zerolog (specifically, all annotations are
// provided using the Annotate method, rather than per-type methods such as
// Str). Errors themselves are created using a similar API, and are always
// automatically logged, so there's no need to manually log errors.
//
// Every Context object has an "execution mode". Currently this only affects
// logging: ExecutionModeProd is the production runtime mode, where logs are
// written via the fast and machine-friendly JSON format. ExecutionModeDev is
// for development/debug purposes, and write logs in a human-friendly, colorful
// format. ExecutionModeUnitTest is for unit test usage only, and all log
// messages are discarded.
//
// Context objects are thread-safe.
//
// For example:
//
//  package main
//
//  import (
//      "errors"
//      "io"
//      "github.com/infralight/go-kit/flycontext"
//  )
//
//  func main() {
//      ctx := flycontext.New("flow-name", flycontext.ExecutionModeProd)
//
//      defer ctx.CatchPanics(func(ctx) {
//          // CatchPanics turns panics into errors, and they will always be
//          // the last error in the context (a.k.a the "resolving error").
//          // Handle them as appropriate for the application.
//          err := ctx.ResolvingError()
//          if errors.Is(err, io.EOF) {
//              // handle this specific error
//          }
//      })
//
//      err := runFlow(ctx)
//      if err != nil {
//          // inspect the context, send it to Firefly, etc.
//          sendContextforDiagnostics(ctx)
//      }
//  }
//
//  func runFlow(ctx *flycontext.Context) error {
//      accountID, err := loadAccountIDFromSomewhere(ctx)
//      if err != nil {
//          return ctx.Stop("AccountError").
//              Err(err).
//              Msg("failed loading account ID")
//      }
//
//      ctx.Annotate("account_id", "firefly-account-id")
//
//      ctx.Info().
//          Interface("start_date", time.Now().UTC()).
//          Msg("Started working on account")
//
//      someOptionalArg, err := loadOptionalArg(ctx, accountID)
//      if err != nil {
//          ctx.Warn("OptionError").
//              Annotate("argument", "bla").
//              Err(err).
//              Msg("failed loading option argument")
//          someOptionaArg = "default"
//      }
//
//      err = flowsMajorLogic(ctx, accountID, someOptionalArg)
//      if err != nil {
//          return ctx.Stop("FlowFailure").
//              Err(err).
//              Msg("failed running major logic")
//      }
//
//      return nil
//  }
//
package flycontext

import (
	"context"
	"github.com/hashicorp/go-retryablehttp"
	"github.com/infralight/go-kit/maps"
	"time"

	"github.com/rs/zerolog"
	"github.com/twharmon/gouid"
)

// Context is a struct for collecting diagnostic information, errors and
// annotations from the execution of a flow by a provider implementation. Every
// context object has its own unique ID. Context objects are mostly used to
// collect and handle errors during execution, including stack tracers; write
// log messages; and provide facilities to recover from unexpected panics.
type Context struct {
	// ID is the unique ID generated for the context object, used for
	// correlations and tracing. It is always included in log messages.
	ID string

	// Name is a string that identifies the flow inwhich the context is meant
	// to be used. For example, "cloud-provider-integration-test" can be used to
	// identify a flow within Firefly that attempts to test an integration with
	// a customer's cloud provider account. The name is purely used for
	// logging/diagnostic purposes, and is always included in log messages.
	Name string

	// Started is the date in which the flow was initiated in UTC time zone.
	Started time.Time

	// HighestErrorLevel includes the highest error level encountered during
	// the processing of the flow. It is useful when aggregating errors.
	HighestErrorLevel ErrorLevel

	// client Retryable HTTP client for annotated alerts.
	client *retryablehttp.Client

	// Context is the wrapped context from the Go standard library
	context.Context // nolint: containedctx

	cancel        context.CancelFunc
	knownErrors   map[string]ErrorClassifier
	errors        *ErrorList
	logger        zerolog.Logger
	isChild       bool
	annotatedData *maps.SafeInterfaceMap
}

// ContextIDLength is the number of characters in a context object's unique ID.
const ContextIDLength = 24

// ExecutionMode denotes the mode of execution. Currently, this only affects
// logging.
type ExecutionMode uint8

const (
	// ExecutionModeProd denotes production runtime. Logs will be written in
	// efficient, machine-friendly JSON format.
	ExecutionModeProd ExecutionMode = iota

	// ExecutionModeDev denotes development/debugging runtime. Logs will be
	// written in human-friendly format.
	ExecutionModeDev

	// ExecutionModeUnitTest denotes unit-test execution. Logs will be
	// discarded.
	ExecutionModeUnitTest
)

// PanicCallback is a function type accepted by the CatchPanics method for
// custom handling of panics by consuming code (i.e. provider implementations
// using this SDK). It accepts the flow object. The error that triggered the
// panic is always the last error in the flow's Errors property, but can also
// be accessed via the ResolvingError method.
type PanicCallback func(*Context)

// New creates a new Context object for the provided flow name. The execution
// mode must be provided. An underlying context.Context object may be provided,
// otherwise a new context.Background() object is used.
func New(
	name string,
	mode ExecutionMode,
	underlyingContext ...context.Context,
) *Context {
	underlying := context.Background()
	if len(underlyingContext) > 0 {
		underlying = underlyingContext[0]
	}

	if flyContext, isFlyContext := underlying.(*Context); isFlyContext {
		return flyContext.With()
	}

	wctx, wcancel := context.WithCancel(underlying)

	annotatedData := maps.CreateSafeInterfaceMap()
	annotatedData.Set("name", name)

	return &Context{
		ID:                gouid.String(ContextIDLength, gouid.MixedCaseAlphaNum),
		Name:              name,
		Started:           time.Now().UTC(),
		knownErrors:       make(map[string]ErrorClassifier),
		errors:            NewErrorList(),
		Context:           wctx,
		cancel:            wcancel,
		logger:            createLogger(mode),
		HighestErrorLevel: 0,
		annotatedData:     annotatedData,
	}
}

// With creates a child context that is identical to ctx. It is useful when
// passing context objects to functions deeper in the code path and wanting to
// add annotations that are only relevant in that deeper function.
// For example:
//
//  func DoSomething(ctx *flycontext.Ctx, name string) {
//      child := fmt.Sprintf("%s/child", name)
//      doSomethingDeeper(ctx.With().Annotate("child", child))
//      ctx.Info().Msg("from parent")
//  }
//
//  func doSomethingDeeper(ctx *flycontext.Context) {
//      ctx.Info().Msg("from child")
//  }
//
// In the above example, the "from parent" log line in DoSomething will not
// include the "child" annotation, while the log line in doSomethingDeeper will.
func (ctx *Context) With() *Context {
	return &Context{
		ID:      ctx.ID,
		Name:    ctx.Name,
		Started: ctx.Started,
		Context: ctx,
		cancel:  ctx.cancel,
		logger:  ctx.logger.With().Logger(),
		isChild: true,
	}
}

// Annotate adds an annotation to the flow, with a string key and a value of
// any type. All log messages written by the context object from that point on
// will include this annotation.
func (ctx *Context) Annotate(key string, value interface{}) *Context {
	ctx.logger = ctx.logger.With().Interface(key, value).Logger()
	ctx.annotatedData.Set(key, value)

	return ctx
}

// Ignore creates a new ignore-level error. See the details of ErrorLevelIgnore
// for more information. Error will automatically be logged.
func (ctx *Context) Ignore(code string) *Error {
	return ctx.NewError(ErrorLevelIgnore, code)
}

// Warn creates a new warn-level error. See the details of ErrorLevelWarn for
// more information. Error will automatically be logged.
func (ctx *Context) Warn(code string) *Error {
	return ctx.NewError(ErrorLevelWarn, code)
}

// Stop creates a new stop-level error. Unless aggregating flow, it is meant to
// be bubbled up the execution chain so that it actually stops. The error will
// include a stack trace. See the details of ErrorLevelStop for more information.
// The error will be logged automatically.
func (ctx *Context) Stop(code string) *Error {
	return ctx.NewError(ErrorLevelStop, code)
}

// Exit creates a new exit-level error and panics. See the details of
// ErrorLevelExit for more information. Error will automatically be logged.
func (ctx *Context) Exit(code string) *Error {
	return ctx.NewError(ErrorLevelExit, code)
}

// KnownError predefines an error code that the flow is known to return in
// certain situations. For example, consuming code can create an error code
// called "ThrottlingError". A classification function must be provided, which
// receives an error value and returns true if that value identifies an error
// of that code. If true, it should also return a level that needs to be
// assigned for the error. This is useful when using automatic error
// classification. For example, the flywheel-provider-aws package can define a
// "ThrottlingError" code, with an ErrorClassifier function that casts the error
// into an aws.Error object, and checks whether that object denotes a throttling
// error.
func (ctx *Context) KnownError(code string, classifier ErrorClassifier) *Context {
	if ctx.isChild {
		return ctx.Context.(*Context).KnownError(code, classifier)
	}

	ctx.knownErrors[code] = classifier

	return ctx
}

// Classify receives an error value, and checks if that value can be classified
// to an error code that was predefined using KnownError. If so, an appropriate
// Error object is created that wraps the actual error. If not, an Error value
// of code "UnknownError" will wrap the error instead. Regardless, the error is
// added to the list of errors in the context and logged.
func (ctx *Context) Classify(msg string, err error) *Error {
	if ctx.isChild {
		return ctx.Context.(*Context).Classify(msg, err)
	}

	var werr *Error

	for code, classifier := range ctx.knownErrors {
		if level, ok := classifier(err); ok {
			werr = ctx.NewError(level, code).Err(err).Msg(msg)

			break
		}
	}

	if werr == nil {
		werr = ctx.NewError(ErrorLevelStop, "UnknownError").Err(err).Msg(msg)
	}

	return werr
}

// NewError appends a new error of the provided level and code to the context
// and return it. It is used internally by the level-specific methods, and
// should only be used in rare situations.
func (ctx *Context) NewError(level ErrorLevel, code string) *Error {
	if ctx.isChild {
		return ctx.Context.(*Context).NewError(level, code)
	}

	err := NewError(level, code, ctx.logger)

	ctx.errors.Append(err)

	if level > ctx.HighestErrorLevel {
		ctx.HighestErrorLevel = level
	}

	return err
}

// Append appends an already existing *Error object to the context
func (ctx *Context) Append(err *Error) {
	if ctx.isChild {
		ctx.Context.(*Context).Append(err)
	}

	ctx.errors.Append(err)
}

// HasEncountered receives an error code, and checks if any of the errors
// encountered during the flow were of that code. If so, that error is returned
// (the _last_ one of that type will be returned, not the first). If not found,
// nil is returned.
func (ctx *Context) HasEncountered(code string) (err *Error) {
	if ctx.isChild {
		return ctx.Context.(*Context).HasEncountered(code)
	}

	for _, potential := range ctx.errors.errors {
		if potential.Code == code {
			err = potential
		}
	}

	return err
}

// HadFatalErrors returns true if any error whose level is Stop or Exit has
// been encountered.
func (ctx *Context) HadFatalErrors() bool {
	if ctx.isChild {
		return ctx.Context.(*Context).HadFatalErrors()
	}

	return ctx.HighestErrorLevel > ErrorLevelWarn
}

// NumErrors returns the number of errors collected during the execution.
func (ctx *Context) NumErrors() int {
	if ctx.isChild {
		return ctx.Context.(*Context).NumErrors()
	}

	return ctx.errors.Len()
}

// Errors returns an ErrorList object that can be used to iterate over all the
// errors collected during the execution.
func (ctx *Context) Errors() error {
	if ctx.isChild {
		return ctx.Context.(*Context).Errors()
	}

	if ctx.NumErrors() == 0 {
		return nil
	}

	return ctx.errors
}

// ResolvingError returns the last error collected during the flow, assuming
// that error was a Stop or Exit error. If the last error was _not_ one of these
// levels, that usually means the flow has not aborted/resolved yet, in which
// case `nil` will be returned.
func (ctx *Context) ResolvingError() *Error {
	if ctx.isChild {
		return ctx.Context.(*Context).ResolvingError()
	}

	if ctx.errors.Len() == 0 {
		return nil
	}

	err := ctx.errors.errors[ctx.errors.Len()-1]
	if err.Level < ErrorLevelStop {
		return nil
	}

	return err
}

const unexpectedPanicValueMsg = "unexpected panic value, see 'panic' annotation for actual value"

// CatchPanics is meant to be used by provider implementations at the beginning
// of flow executions in order to catch and recover from panics. The caught
// panic will be added to the flow as its ResolvingError, and the provided
// callback function (if provided), will be called with the flow object as its
// only argument. This allows consuming code to execute custom behavior.
func (ctx *Context) CatchPanics(callback PanicCallback) {
	if ctx.isChild {
		ctx.Context.(*Context).CatchPanics(callback)
		return
	}

	r := recover()
	if r == nil {
		return
	}

	switch v := r.(type) {
	case *Error:
		// Panic value is our own Error type. If error was created from flow
		// itself, it will already be the last one in the flow; if not, add it
		// in there. This way we are catching manually created Errors too and
		// preventing developer mistakes.
		if rerr := ctx.ResolvingError(); rerr != v {
			ctx.errors.Append(v)
		}
	case string:
		// Turn this into an Error. Since this was caught in a recover, then
		// it's either a Stop error or an Exit error. TODO: determine which,
		// for now mark it as a Stop
		ctx.Stop("UnexpectedError").Msg(v) // nolint: errcheck
	case error:
		ctx.Stop("UnexpectedError").Err(v).Msg("panic detected") // nolint: errcheck
	default:
		ctx.Stop("UnexpectedError").Annotate("panic_value", v).Msg(unexpectedPanicValueMsg) // nolint: errcheck
	}

	if callback != nil {
		callback(ctx)
	}
}

// Cancel adds a Stop-level error to the context (error message is the provided
// `reason` value) and tells the flow to abandon its work (this is done by
// calling the underlying context.Context object's `cancel` function). It is the
// job of the flow itself to listen on the context object's cancellation
// channel (returned by the `Done` method) for cancellation events and actually
// run whatever cancellation logic it needs.
func (ctx *Context) Cancel(code, reason string) error {
	if ctx.isChild {
		return ctx.Context.(*Context).Cancel(code, reason)
	}

	err := ctx.Stop(code).Msgf("flow cancelled: %s", reason)

	ctx.cancel()

	return err
}
