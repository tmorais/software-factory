package forge

import (
	"context"
	"time"

	"go.temporal.io/sdk/activity"
)

// Beat calls hb now and every `every` until the returned stop func is called or ctx ends.
// Long activities (RunAgent, AutoFix, RunChecks) have a 2-minute HeartbeatTimeout.
// A nil hb uses activity.RecordHeartbeat; a zero every means 20s.
func Beat(ctx context.Context, hb func(context.Context), every time.Duration) func() {
	if hb == nil {
		hb = func(ctx context.Context) { activity.RecordHeartbeat(ctx) }
	}
	if every == 0 {
		every = 20 * time.Second
	}
	hb(ctx)
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-t.C:
				hb(ctx)
			}
		}
	}()
	return func() { close(done) }
}
