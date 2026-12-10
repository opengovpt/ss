//go:build unix

package main

import (
	"context"
	"os/signal"
	"syscall"
	"testing"
	"time"
)

func TestUntilAskedToEndSIGHUP(t *testing.T) {
	// When SIGHUP is ignored (e.g. nohup), untilAskedToEnd must not intercept it.
	signal.Ignore(syscall.SIGHUP)
	defer signal.Reset(syscall.SIGHUP)

	ctx, stop := untilAskedToEnd(context.Background())
	defer stop()

	_ = syscall.Kill(syscall.Getpid(), syscall.SIGHUP)
	select {
	case <-ctx.Done():
		t.Fatal("SIGHUP canceled context even though SIGHUP was ignored (nohup)")
	case <-time.After(100 * time.Millisecond):
	}
}
