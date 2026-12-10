package progress

import (
	"context"
	"testing"
	"time"
)

func TestWithSinkForwardsLogLines(t *testing.T) {
	var got []Event
	ctx := WithSink(context.Background(), func(ev Event) {
		got = append(got, ev)
	})

	Logf(ctx, "patching %s", "Deployment/navidrome")

	if len(got) != 1 {
		t.Fatalf("got %d events, want 1", len(got))
	}
	if got[0].Kind != KindLog {
		t.Fatalf("kind = %q, want %q", got[0].Kind, KindLog)
	}
	if got[0].Message != "patching Deployment/navidrome" {
		t.Fatalf("message = %q", got[0].Message)
	}
	if got[0].Time.IsZero() {
		t.Fatal("expected timestamp to be filled in")
	}
}

func TestLogfWithoutSinkIsNoop(t *testing.T) {
	// Must not panic when no frontend is listening.
	Logf(context.Background(), "ignored %d", 1)
}

func TestEmitKeepsExplicitTimestamp(t *testing.T) {
	want := time.Unix(1700000000, 0)
	var got Event
	ctx := WithSink(context.Background(), func(ev Event) { got = ev })

	Emit(ctx, Event{Kind: KindResult, Status: "ok", Time: want})

	if !got.Time.Equal(want) {
		t.Fatalf("time = %v, want %v", got.Time, want)
	}
}
