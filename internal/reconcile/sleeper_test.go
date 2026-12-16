package reconcile

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestNewTimerSleeper(t *testing.T) {
	t.Run("builds a sleeper", func(t *testing.T) {
		assert.Equal(t, &TimerSleeper{}, NewTimerSleeper())
	})
}

func TestTimerSleeper_Sleep(t *testing.T) {
	t.Run("returns after the duration", func(t *testing.T) {
		got := NewTimerSleeper().Sleep(t.Context(), time.Millisecond)

		assert.NoError(t, got)
	})

	t.Run("returns the context error when canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		got := NewTimerSleeper().Sleep(ctx, time.Hour)

		assert.ErrorIs(t, got, context.Canceled)
	})
}
