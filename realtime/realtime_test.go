package realtime_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amir1430/gamify/realtime"
)

// publisher is a Transport without Broadcast: Broadcast falls back to one Publish per channel.
type publisher struct {
	realtime.Transport
	sent []string
	fail string
}

func (p *publisher) Publish(_ context.Context, channel string, data []byte) error {
	if channel == p.fail {
		return errors.New("down")
	}
	p.sent = append(p.sent, channel+"="+string(data))
	return nil
}

type broadcaster struct {
	publisher
	calls int
}

func (b *broadcaster) Broadcast(_ context.Context, channels []string, data []byte) error {
	b.calls++
	return nil
}

func TestBroadcast(t *testing.T) {
	ctx := context.Background()
	p := &publisher{fail: "user:2"}
	err := realtime.Broadcast(ctx, p, []string{"user:1", "user:2", "user:3"}, []byte("x"))
	if err == nil || !strings.Contains(err.Error(), "user:2") {
		t.Fatalf("err %v", err)
	}
	if strings.Join(p.sent, ",") != "user:1=x,user:3=x" {
		t.Fatalf("sent %v", p.sent)
	}

	b := &broadcaster{}
	if err := realtime.Broadcast(ctx, b, []string{"user:1", "user:2"}, []byte("x")); err != nil || b.calls != 1 || len(b.sent) != 0 {
		t.Fatalf("err %v, calls %d, published %v", err, b.calls, b.sent)
	}
	if err := realtime.Broadcast(ctx, b, nil, []byte("x")); err != nil || b.calls != 1 {
		t.Fatalf("no channels: err %v, calls %d", err, b.calls)
	}
}

// A panic fails its own call, with nothing of it told to the client.
func TestCallRecovers(t *testing.T) {
	ctx := context.Background()
	r := realtime.NewRouter()
	r.Handle("x.panic", func(context.Context, int64, []byte) ([]byte, error) { panic("secret") })
	r.Handle("x.ok", func(_ context.Context, _ int64, b []byte) ([]byte, error) { return b, nil })
	want := realtime.ClientError{Code: realtime.CodeInternal, Message: "internal error"}
	if out, err := r.Call(ctx, "x.panic", "1", nil); out != nil || err == nil || *err != want {
		t.Fatalf("panicking handler: %q %v", out, err)
	}
	if out, err := r.Call(ctx, "x.ok", "1", []byte("{}")); err != nil || string(out) != "{}" {
		t.Fatalf("next call: %q %v", out, err)
	}
	r.Check = func(context.Context, int64, string) error { panic("secret") }
	if out, err := r.Call(ctx, "x.ok", "1", nil); out != nil || err == nil || *err != want {
		t.Fatalf("panicking check: %q %v", out, err)
	}
}
