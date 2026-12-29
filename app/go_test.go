package app

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amir1430/gamify/gameconfig"
	"github.com/amir1430/gamify/realtime"
)

func TestGoRestarts(t *testing.T) {
	old := goBackoff
	goBackoff = 5 * time.Millisecond
	defer func() { goBackoff = old }()
	a := &App{
		Games:    gameconfig.NewService(nil, nil),
		Realtime: blockingTransport{},
		Router:   realtime.NewRouter(),
		HTTP:     http.NewServeMux(),
		cfg:      Config{HTTPAddr: freeAddr(t), MetricsAddr: "off"},
	}
	var runs atomic.Int64
	stopped := make(chan struct{})
	a.Go("w", func(ctx context.Context) error {
		if runs.Add(1) == 1 {
			return errors.New("boom")
		}
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	time.Sleep(200 * time.Millisecond)
	if got := runs.Load(); got != 2 {
		t.Fatalf("ran %d times, want 2", got)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("worker did not stop on shutdown")
	}
	if got := runs.Load(); got != 2 {
		t.Fatalf("restarted after shutdown: %d runs", got)
	}
}

// A panic in a worker, a loop or a reconciler is logged, and the rest keeps running.
func TestPanicsDontEndTheProcess(t *testing.T) {
	old := goBackoff
	goBackoff = 5 * time.Millisecond
	defer func() { goBackoff = old }()
	a := &App{
		Games:    gameconfig.NewService(nil, nil),
		Realtime: blockingTransport{},
		Router:   realtime.NewRouter(),
		HTTP:     http.NewServeMux(),
		cfg:      Config{HTTPAddr: freeAddr(t), MetricsAddr: "off"},
	}
	var worker, loop, job, next atomic.Int64
	a.Go("w", func(context.Context) error { worker.Add(1); panic("boom") })
	a.Loop(10*time.Millisecond, func(context.Context) { loop.Add(1); panic("boom") })
	a.Reconcile(func(context.Context) { job.Add(1); panic("boom") })
	a.Reconcile(func(context.Context) { next.Add(1) })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	a.reconcilePass(ctx)
	a.reconcilePass(ctx)
	time.Sleep(200 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for name, n := range map[string]*atomic.Int64{"worker": &worker, "loop": &loop, "job": &job, "the job after it": &next} {
		if n.Load() < 2 {
			t.Errorf("%s ran %d times, want 2 or more", name, n.Load())
		}
	}
}
