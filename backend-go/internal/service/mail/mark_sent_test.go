package mail

import (
	"context"
	"errors"
	"testing"
)

func TestMarkSentInsisteAunqueSeCanceleLaRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls := 0
	err := MarkSent(ctx, func(ctx context.Context) error {
		if calls++; calls == 1 {
			return errors.New("la base no respondió")
		}
		return ctx.Err()
	})
	if err != nil || calls != 2 {
		t.Fatalf("err = %v, intentos = %d", err, calls)
	}
}
