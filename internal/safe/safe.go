// Package safe runs a brand's code (RPC handlers, reconcilers, loops, payment drivers) so that its
// panic becomes an error. A panic in a goroutine nobody recovers ends the process for every player.
package safe

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
)

// ErrPanic is in the chain of the error Do returns for a panic.
var ErrPanic = errors.New("panic")

// Do returns f's error. If f panics it logs the panic with its stack, under what, and returns an
// error wrapping ErrPanic. f's deferred calls have run by then: open transactions are rolled back
// and locks released, if f does both with defer.
func Do(ctx context.Context, what string, f func() error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			slog.ErrorContext(ctx, "panic", "in", what, "panic", p, "stack", string(debug.Stack()))
			err = fmt.Errorf("%w: %v", ErrPanic, p)
		}
	}()
	return f()
}
