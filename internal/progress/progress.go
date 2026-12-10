// Package progress streams execution progress from engine handlers to
// frontends. Handlers report human-readable log lines through the context; the
// engine decorates them with the step metadata it owns. This keeps the plumbing
// identical for every action type (talosctl subprocess output, Kubernetes
// patches, Flux suspend/resume, ...).
package progress

import (
	"context"
	"fmt"
	"time"

	"github.com/rykhalskyi/killswitch/internal/config"
)

// Kind classifies a progress event.
type Kind string

const (
	// KindStart marks a step that is about to run.
	KindStart Kind = "start"
	// KindLog is an incremental output or detail line emitted by a handler.
	KindLog Kind = "log"
	// KindResult marks a finished step.
	KindResult Kind = "result"
)

// Event is one progress update emitted while executing a switch.
type Event struct {
	Kind     Kind
	Step     int
	Total    int
	Switch   string
	Action   string
	Resource config.Resource
	Status   string // "running", "ok" or "error"
	Message  string
	Err      error
	Time     time.Time
}

// Func receives progress events. It is called from the goroutine running the
// transition, which may differ from the UI goroutine.
type Func func(Event)

type sinkKey struct{}

// WithSink returns a context whose handlers report progress through fn.
func WithSink(ctx context.Context, fn Func) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, sinkKey{}, fn)
}

// Emit forwards ev to the sink stored in ctx, if any. The timestamp is filled
// in when the event was not created with one.
func Emit(ctx context.Context, ev Event) {
	fn, ok := ctx.Value(sinkKey{}).(Func)
	if !ok || fn == nil {
		return
	}
	if ev.Time.IsZero() {
		ev.Time = time.Now()
	}
	fn(ev)
}

// Logf emits a log line through the sink in ctx. Handlers that have no sink
// installed (for example in unit tests) simply drop the line.
func Logf(ctx context.Context, format string, args ...any) {
	Emit(ctx, Event{Kind: KindLog, Message: fmt.Sprintf(format, args...)})
}
