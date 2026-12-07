package actions

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rykhalskyi/killswitch/internal/progress"
)

func reachableDial(ctx context.Context, _, _ string) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	a, b := net.Pipe()
	_ = b.Close()
	return a, nil
}

func TestNodeUpReportsCanceledContext(t *testing.T) {
	c := &TalosCLI{DialContext: reachableDial}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	up, err := c.NodeUp(ctx, "192.168.2.235")
	if up {
		t.Fatal("NodeUp reported up for a canceled context")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("NodeUp error = %v, want context.Canceled", err)
	}
}

func TestNodeUpTreatsDialFailureAsDown(t *testing.T) {
	c := &TalosCLI{DialContext: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("connection refused")
	}}

	up, err := c.NodeUp(context.Background(), "192.168.2.235")
	if up || err != nil {
		t.Fatalf("NodeUp = %v, %v; want false, nil", up, err)
	}
}

func TestWaitDownFailsWhenContextIsCanceled(t *testing.T) {
	c := &TalosCLI{
		DialContext: reachableDial,
		Timeout:     5 * time.Second,
		Interval:    5 * time.Millisecond,
	}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	defer cancel()

	err := c.waitDown(ctx, "192.168.2.235", 0)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("waitDown error = %v, want context.Canceled", err)
	}
}

func TestWaitDownFailsOnTimeout(t *testing.T) {
	c := &TalosCLI{
		DialContext: reachableDial,
		Timeout:     30 * time.Millisecond,
		Interval:    5 * time.Millisecond,
	}

	if err := c.waitDown(context.Background(), "192.168.2.235", 0); err == nil {
		t.Fatal("waitDown reported success while the node stayed reachable")
	}
}

func TestShutdownFailsOnCanceledContext(t *testing.T) {
	c := NewTalosCLI()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := c.Shutdown(ctx, "192.168.2.235", 0); err == nil {
		t.Fatal("Shutdown reported success with a canceled context")
	}
}

func TestShutdownSkipsNodeThatIsAlreadyDown(t *testing.T) {
	c := &TalosCLI{DialContext: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("connection refused")
	}}

	if err := c.Shutdown(context.Background(), "192.168.2.235", 0); err != nil {
		t.Fatalf("Shutdown = %v, want nil for an already-down node", err)
	}
}

func TestShutdownStreamsCommandOutput(t *testing.T) {
	script := filepath.Join(t.TempDir(), "fake-talosctl")
	body := "#!/bin/sh\necho 'Graceful shutdown started'\necho 'node powered off'\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("writing fake talosctl: %v", err)
	}

	// First probe sees the node up so the command runs; later probes see it
	// down so waitDown completes immediately.
	calls := 0
	c := &TalosCLI{
		Command:  script,
		Interval: 5 * time.Millisecond,
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			calls++
			if calls == 1 {
				a, b := net.Pipe()
				_ = b.Close()
				return a, nil
			}
			return nil, errors.New("connection refused")
		},
	}

	var logs []string
	ctx := progress.WithSink(context.Background(), func(ev progress.Event) {
		if ev.Kind == progress.KindLog {
			logs = append(logs, ev.Message)
		}
	})

	if err := c.Shutdown(ctx, "192.168.2.235", time.Second); err != nil {
		t.Fatalf("Shutdown = %v", err)
	}

	joined := strings.Join(logs, "\n")
	for _, want := range []string{"running: ", "Graceful shutdown started", "node powered off", "is down after"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in streamed log:\n%s", want, joined)
		}
	}
}
