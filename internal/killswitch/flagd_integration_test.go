//go:build integration

package killswitch

import (
	"context"
	"os"
	"testing"

	flagd "github.com/open-feature/go-sdk-contrib/providers/flagd/pkg"
	"github.com/open-feature/go-sdk/openfeature"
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
	p, err := flagd.NewProvider(flagd.WithHost(host), flagd.WithPort(8013))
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
