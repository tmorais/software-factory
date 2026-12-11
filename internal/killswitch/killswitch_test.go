package killswitch

import (
	"context"
	"testing"

	"github.com/open-feature/go-sdk/openfeature"
	"github.com/open-feature/go-sdk/openfeature/memprovider"
)

func clientWith(t *testing.T, flags map[string]bool) openfeature.IClient {
	t.Helper()
	m := map[string]memprovider.InMemoryFlag{}
	for k, v := range flags {
		state := "off"
		if v {
			state = "on"
		}
		m[k] = memprovider.InMemoryFlag{
			Key: k, State: memprovider.Enabled, DefaultVariant: state,
			Variants: map[string]any{"on": true, "off": false},
		}
	}
	domain := t.Name()
	if err := openfeature.SetNamedProviderAndWait(domain, memprovider.NewInMemoryProvider(m)); err != nil {
		t.Fatal(err)
	}
	return openfeature.NewClient(domain)
}

func TestOpenFeatureChecker(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name  string
		flags map[string]bool
		want  bool
	}{
		{"all off", map[string]bool{GlobalFlag: false, ClassFlag("cve-patch"): false}, false},
		{"global on", map[string]bool{GlobalFlag: true, ClassFlag("cve-patch"): false}, true},
		{"class on", map[string]bool{GlobalFlag: false, ClassFlag("cve-patch"): true}, true},
		{"class flag missing fails closed", map[string]bool{GlobalFlag: false}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, reason, _ := NewOpenFeatureChecker(clientWith(t, tc.flags)).Killed(ctx, "cve-patch")
			if got != tc.want {
				t.Fatalf("killed=%v want %v (reason %q)", got, tc.want, reason)
			}
		})
	}
}
