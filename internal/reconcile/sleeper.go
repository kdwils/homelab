package reconcile

import (
	"context"
	"time"
)

type TimerSleeper struct{}

func NewTimerSleeper() *TimerSleeper {
	return &TimerSleeper{}
}

func (s *TimerSleeper) Sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
