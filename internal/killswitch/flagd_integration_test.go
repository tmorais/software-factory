//go:build integration

package killswitch

import (
	"context"
	"os"
	"testing"

	"github.com/open-feature/go-sdk/openfeature"

	"github.com/tmorais/software-factory/internal/killswitch/flagdprovider"
)

// Run with flagd serving deploy/flags/factory-flags.flagd.json:
//
//	make flagd &  # or docker compose up flagd
//	go test -tags integration ./internal/killswitch/
func TestAgainstRealFlagd(t *testing.T) {
	host := os.Getenv("FLAGD_HOST")
	if host == "" {
		host = "localhost"
	}
	p, err := flagdprovider.New(host, 8013)
	if err != nil {
		t.Fatal(err)
	}
	if err := openfeature.SetNamedProviderAndWait("it", p); err != nil {
		t.Fatal(err)
	}
	c := NewOpenFeatureChecker(openfeature.NewClient("it"))
	killed, reason, err := c.Killed(context.Background(), "dependency-upgrade")
	if err != nil || killed {
		t.Fatalf("expected not killed with default flags, got killed=%v reason=%q err=%v", killed, reason, err)
	}
	killed, _, _ = c.Killed(context.Background(), "not-a-class")
	if !killed {
		t.Fatal("unknown class must fail closed")
	}
}
