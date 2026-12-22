package provider

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc"
)

func TestEveryCallHasADeadline(t *testing.T) {
	left := func(ctx context.Context) time.Duration {
		var out time.Duration
		err := withDeadline(time.Minute)(ctx, "/m", nil, nil, nil, func(ctx context.Context, _ string, _, _ any, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
			d, ok := ctx.Deadline()
			if !ok {
				t.Fatal("the call has no deadline")
			}
			out = time.Until(d)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := left(context.Background()); got <= 50*time.Second || got > time.Minute {
		t.Errorf("a call with no deadline got %v, want a minute", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	if got := left(ctx); got <= time.Minute {
		t.Errorf("a call with its own deadline got %v, want to keep it", got)
	}
}
