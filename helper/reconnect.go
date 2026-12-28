package helper

import (
	"context"
	"time"
)

// Reconnect calls attempt until it succeeds, waiting between attempts for
// minDelay, doubling each time up to maxDelay. onFail is called after each
// failure, before waiting. It returns false if the context ended first.
func Reconnect(ctx context.Context, minDelay, maxDelay time.Duration, attempt func() error, onFail func(err error, retryIn time.Duration)) bool {
	delay := minDelay
	for {
		err := attempt()
		if ctx.Err() != nil {
			return false
		}
		if err == nil {
			return true
		}
		onFail(err, delay)
		select {
		case <-ctx.Done():
			return false
		case <-time.After(delay):
		}
		if delay *= 2; delay > maxDelay {
			delay = maxDelay
		}
	}
}
