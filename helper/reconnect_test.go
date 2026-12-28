package helper

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestReconnect_RetriesWithBackoff(t *testing.T) {
	attempts := 0
	var delays []time.Duration
	ok := Reconnect(context.Background(), time.Millisecond, 4*time.Millisecond,
		func() error {
			if attempts++; attempts < 5 {
				return errors.New("not yet")
			}
			return nil
		},
		func(_ error, retryIn time.Duration) { delays = append(delays, retryIn/time.Millisecond) })
	if !ok || attempts != 5 {
		t.Fatalf("Reconnect() = %v after %d attempts, want true after 5", ok, attempts)
	}
	want := []time.Duration{1, 2, 4, 4}
	if len(delays) != len(want) {
		t.Fatalf("delays = %v, want %v", delays, want)
	}
	for i := range want {
		if delays[i] != want[i] {
			t.Fatalf("delays = %v, want %v", delays, want)
		}
	}
}

func TestReconnect_StopsOnShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ok := Reconnect(ctx, time.Hour, time.Hour,
		func() error { return errors.New("down") },
		func(error, time.Duration) { cancel() })
	if ok {
		t.Fatal("Reconnect() = true after shutdown, want false")
	}
}
