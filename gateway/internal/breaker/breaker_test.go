package breaker

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDo_PassThrough_OnSuccess(t *testing.T) {
	b := New("test", Config{MaxFailures: 3, OpenDuration: 100})
	called := 0
	err := b.Do(context.Background(), func(_ context.Context) error {
		called++
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, 1, called)
	assert.Equal(t, "closed", b.State())
}

func TestDo_TripsAfterThreshold(t *testing.T) {
	b := New("test", Config{MaxFailures: 2, OpenDuration: 100})
	for i := 0; i < 3; i++ {
		_ = b.Do(context.Background(), func(_ context.Context) error { return errors.New("boom") })
	}
	err := b.Do(context.Background(), func(_ context.Context) error {
		t.Fatal("should not be called when open")
		return nil
	})
	require.Error(t, err)
	assert.Equal(t, "open", b.State())
}
