package play

import (
	"context"
	"testing"
	"time"
)

func TestTimeoutMessage(t *testing.T) {
	for _, c := range []struct {
		limit time.Duration
		mode  string
		want  string
	}{
		{30 * time.Second, "O2", "The build took longer than 30 s. Try again, or use dev."},
		{30 * time.Second, "release", "The build took longer than 30 s. Try again, or use dev."},
		{30 * time.Second, "dev", "The build took longer than 30 s. Try again."},
		{1500 * time.Millisecond, "O2", "The build took longer than 1.5s. Try again, or use dev."},
	} {
		if got := timeoutMessage(c.limit, c.mode); got != c.want {
			t.Errorf("timeoutMessage(%v, %q) = %q, want %q", c.limit, c.mode, got, c.want)
		}
	}
}

// blockingServer has a 50 ms build limit and a compiler that waits for its context.
func blockingServer() *Server {
	lim := DefaultLimits
	lim.Timeout = 50 * time.Millisecond
	return New(Options{Limits: lim, Run: func(ctx context.Context, dir string, args, env []string) ([]byte, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}})
}

func TestBuildTimeout(t *testing.T) {
	s := blockingServer()
	_, other, ok, took := s.build(context.Background(), t.TempDir(), "O2")
	if ok {
		t.Fatal("a build past the limit worked")
	}
	if want := timeoutMessage(50*time.Millisecond, "O2"); other != want {
		t.Errorf("error %q, want %q", other, want)
	}
	if took < 50*time.Millisecond {
		t.Errorf("took %v, less than the limit", took)
	}
}

// A canceled request is not a timeout: the message must not blame the build.
func TestBuildCanceledIsNotTimeout(t *testing.T) {
	s := blockingServer()
	s.opt.Limits.Timeout = time.Minute
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	_, other, ok, _ := s.build(ctx, t.TempDir(), "O2")
	if ok {
		t.Fatal("a canceled build worked")
	}
	if other == timeoutMessage(time.Minute, "O2") {
		t.Errorf("a canceled request got the timeout message %q", other)
	}
}

// BuildMillis counts the build alone. Millis counts the whole request.
func TestBuildMillis(t *testing.T) {
	const pause = 40 * time.Millisecond
	s := New(Options{Run: func(ctx context.Context, dir string, args, env []string) ([]byte, error) {
		time.Sleep(pause)
		return nil, nil
	}})
	res, err := s.Compile(context.Background(), &Request{Source: "package main\n\nfunc main() {}\n", Mode: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK {
		t.Fatalf("build failed: %q", res.Error)
	}
	if res.BuildMillis < pause.Milliseconds() || res.BuildMillis > res.Millis {
		t.Errorf("buildMillis %d, millis %d: want %d <= buildMillis <= millis", res.BuildMillis, res.Millis, pause.Milliseconds())
	}
}
