package errorreport

import (
	"fmt"
	"os"
	"path"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/getsentry/sentry-go"
)

const ScrubbedMessage = "Error details withheld to protect network data."

const PanicMessage = "Tool handler panicked; details withheld to protect network data."

const ModulePath = "github.com/oliverames/ames-unifi-mcp"

var (
	enabled atomic.Bool

	safeTypeName = regexp.MustCompile(`^[A-Za-z_*\[\]][A-Za-z0-9_.*\[\]]{0,63}$`)
	safeTagValue = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)
	safeModule   = regexp.MustCompile(`^[A-Za-z0-9_.~/-]{1,200}$`)
	safeFunction = regexp.MustCompile(`^[A-Za-z0-9_.*()\[\]{}/-]{1,200}$`)
	safeFileBase = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}\.(go|s)$`)

	safeTagKeys     = map[string]bool{"tool": true, "source": true}
	safeContextKeys = map[string]bool{"runtime": true, "os": true}
)

func Init(dsn, release string) bool {
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return false
	}
	err := sentry.Init(sentry.ClientOptions{
		Dsn:              dsn,
		Release:          release,
		SendDefaultPII:   false,
		TracesSampleRate: 0,
		DataCollection: &sentry.DataCollection{
			UserInfo:    sentry.Set(false),
			Cookies:     &sentry.KeyValueCollectionBehavior{Mode: sentry.CollectionOff},
			HTTPHeaders: &sentry.HeaderCollectionConfig{Request: &sentry.KeyValueCollectionBehavior{Mode: sentry.CollectionOff}, Response: &sentry.KeyValueCollectionBehavior{Mode: sentry.CollectionOff}},
			HTTPBodies:  []sentry.BodyType{},
			QueryParams: &sentry.KeyValueCollectionBehavior{Mode: sentry.CollectionOff},
		},
		// A non-empty value stops the SDK from filling in the hostname.
		ServerName:       "ames-unifi-mcp",
		MaxBreadcrumbs:   -1,
		BeforeBreadcrumb: func(*sentry.Breadcrumb, *sentry.BreadcrumbHint) *sentry.Breadcrumb { return nil },
		BeforeSend:       func(event *sentry.Event, _ *sentry.EventHint) *sentry.Event { return ScrubEvent(event) },
		BeforeSendTransaction: func(*sentry.Event, *sentry.EventHint) *sentry.Event {
			return nil
		},
	})
	if err != nil {
		// The error text can echo the DSN, so report only that it failed.
		fmt.Fprintln(os.Stderr, "Sentry error reporting disabled: invalid SENTRY_DSN.")
		return false
	}
	enabled.Store(true)
	return true
}

func Enabled() bool { return enabled.Load() }

func Flush(timeout time.Duration) bool {
	if !enabled.Load() {
		return true
	}
	return sentry.Flush(timeout)
}

// RecoverTool must be deferred directly by the tool handler, or recover() returns nil.
func RecoverTool(tool string, errp *error) {
	v := recover()
	if v == nil {
		return
	}
	CapturePanic(tool, v)
	if errp != nil {
		*errp = fmt.Errorf("internal error in tool %s", SafeToolName(tool))
	}
}

func CapturePanic(tool string, v any) {
	if !enabled.Load() {
		return
	}
	name := SafeToolName(tool)
	typ := PanicType(v)
	handled := true
	event := sentry.NewEvent()
	event.Level = sentry.LevelError
	event.Exception = []sentry.Exception{{
		Type:       typ,
		Value:      PanicMessage,
		Stacktrace: recoverStacktrace(),
		Mechanism:  &sentry.Mechanism{Type: "recover", Handled: &handled},
	}}
	event.Tags = map[string]string{"tool": name, "source": "tool_panic"}
	event.Fingerprint = []string{"tool-panic", name, typ}
	sentry.CaptureEvent(event)
}

// recoverStacktrace trims recovery frames (more recent than runtime.gopanic)
// so the panic site is the last frame. Oldest frame first, as sentry-go sends.
func recoverStacktrace() *sentry.Stacktrace {
	pcs := make([]uintptr, 100)
	n := runtime.Callers(2, pcs)
	if n == 0 {
		return nil
	}
	var raw []runtime.Frame
	frames := runtime.CallersFrames(pcs[:n])
	for {
		f, more := frames.Next()
		raw = append(raw, f)
		if !more {
			break
		}
	}
	start := -1
	for i, f := range raw {
		if f.Function == "runtime.gopanic" {
			start = i + 1
			break
		}
	}
	if start < 0 {
		start = 0
		for start < len(raw) && strings.HasSuffix(raw[start].Function, ".CapturePanic") {
			start++
		}
	}
	out := make([]sentry.Frame, 0, len(raw)-start)
	for i := len(raw) - 1; i >= start; i-- {
		module, function := splitFrameFunction(raw[i].Function)
		if module == "runtime" {
			continue
		}
		out = append(out, sentry.Frame{
			Module:   module,
			Function: function,
			Filename: path.Base(raw[i].File),
			AbsPath:  raw[i].File,
			Lineno:   raw[i].Line,
			InApp:    module == ModulePath || strings.HasPrefix(module, ModulePath+"/"),
		})
	}
	if len(out) == 0 {
		return nil
	}
	return &sentry.Stacktrace{Frames: out}
}

func splitFrameFunction(fn string) (module, function string) {
	base := 0
	if i := strings.LastIndex(fn, "/"); i >= 0 {
		base = i + 1
	}
	if i := strings.Index(fn[base:], "."); i >= 0 {
		return fn[:base+i], fn[base+i+1:]
	}
	return fn, ""
}

func SafeToolName(name string) string {
	if safeTagValue.MatchString(name) {
		return name
	}
	return "unknown"
}

func PanicType(v any) string {
	name := fmt.Sprintf("%T", v)
	if safeTypeName.MatchString(name) {
		return name
	}
	return "panic"
}

func ScrubEvent(event *sentry.Event) *sentry.Event {
	if event == nil {
		return nil
	}
	event.Request = nil
	event.User = sentry.User{}
	event.ServerName = ""
	event.Breadcrumbs = nil
	event.Modules = nil
	event.Threads = nil
	event.Attachments = nil
	event.Transaction = ""
	event.Logger = ""
	if event.Message != "" {
		event.Message = ScrubbedMessage
	}
	for key := range event.Contexts {
		if !safeContextKeys[key] {
			delete(event.Contexts, key)
		}
	}
	for key, value := range event.Tags {
		if !safeTagKeys[key] || !safeTagValue.MatchString(value) {
			delete(event.Tags, key)
		}
	}
	for i := range event.Exception {
		ex := &event.Exception[i]
		if !safeTypeName.MatchString(ex.Type) {
			ex.Type = "Error"
		}
		if ex.Value != PanicMessage {
			ex.Value = ScrubbedMessage
		}
		ex.Module = ""
		if ex.Mechanism != nil {
			ex.Mechanism.Data = nil
			ex.Mechanism.Description = ""
		}
		if ex.Stacktrace != nil {
			ex.Stacktrace.Frames = scrubFrames(ex.Stacktrace.Frames)
		}
	}
	return event
}

// Absolute paths name the build machine's home directory, so files are rebuilt from package path and base name.
func scrubFrames(frames []sentry.Frame) []sentry.Frame {
	out := frames[:0]
	for _, f := range frames {
		file := f.AbsPath
		if file == "" {
			file = f.Filename
		}
		base := path.Base(strings.ReplaceAll(file, `\`, "/"))
		if !safeFileBase.MatchString(base) {
			continue
		}
		if f.Module != "" && !safeModule.MatchString(f.Module) {
			continue
		}
		if f.Function != "" && !safeFunction.MatchString(f.Function) {
			continue
		}
		switch {
		case f.Module == ModulePath:
			f.Filename = base
		case strings.HasPrefix(f.Module, ModulePath+"/"):
			f.Filename = strings.TrimPrefix(f.Module, ModulePath+"/") + "/" + base
		case f.Module != "":
			f.Filename = f.Module + "/" + base
		default:
			f.Filename = base
		}
		f.AbsPath = ""
		f.Vars = nil
		f.PreContext = nil
		f.ContextLine = ""
		f.PostContext = nil
		f.Package = ""
		out = append(out, f)
	}
	return out
}
