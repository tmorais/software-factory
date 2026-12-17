package killswitch

import (
	"context"
	"encoding/json"
	"os"
	"testing"
)

func TestKilledForRepo(t *testing.T) {
	ctx := context.Background()
	const other = "acme/other"
	cases := []struct {
		name  string
		flags map[string]bool
		repo  string
		want  bool
	}{
		// spec: S71-1
		{"self repo, flag on", map[string]bool{SelfHostingFlag: true}, DefaultSelfRepo, true},
		// spec: S71-1
		{"mixed case", map[string]bool{SelfHostingFlag: true}, "TMorais/Software-Factory", true},
		// spec: S71-2
		{"other repo, flag on", map[string]bool{SelfHostingFlag: true}, other, false},
		// spec: S71-3 (flagd unreachable or flag missing: the provider returns an error)
		{"self repo, flag missing fails closed", map[string]bool{}, DefaultSelfRepo, true},
		// spec: S71-2
		{"other repo, flag missing", map[string]bool{}, other, false},
		// spec: S71-5
		{"self repo, flag off", map[string]bool{SelfHostingFlag: false}, DefaultSelfRepo, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, reason, _ := NewOpenFeatureChecker(clientWith(t, tc.flags)).KilledForRepo(ctx, tc.repo)
			if got != tc.want {
				t.Fatalf("killed=%v want %v (reason %q)", got, tc.want, reason)
			}
		})
	}
}

// spec: S71-3
func TestKilledForRepoMissingFlagReportsError(t *testing.T) {
	c := NewOpenFeatureChecker(clientWith(t, map[string]bool{}))
	killed, _, err := c.KilledForRepo(context.Background(), DefaultSelfRepo)
	if !killed || err == nil {
		t.Fatalf("self repo must fail closed with an error, got killed=%v err=%v", killed, err)
	}
}

// spec: S71-1, S71-2
func TestWithSelfRepoReplacesDefault(t *testing.T) {
	if killed, _, _ := (Static{SelfHosting: true, SelfRepo: "Acme/Self"}).KilledForRepo(context.Background(), "acme/self"); !killed {
		t.Fatal("static self repo match must ignore case")
	}
	c := NewOpenFeatureChecker(clientWith(t, map[string]bool{SelfHostingFlag: true})).WithSelfRepo("acme/self")
	if killed, _, _ := c.KilledForRepo(context.Background(), "acme/self"); !killed {
		t.Fatal("configured self repo must be governed")
	}
	if killed, _, _ := c.KilledForRepo(context.Background(), DefaultSelfRepo); killed {
		t.Fatal("default repo is no longer governed once configured")
	}
}

// spec: S71-5
func TestSelfHostingFlagDefinedOffInFlagd(t *testing.T) {
	b, err := os.ReadFile("../../deploy/flags/factory-flags.flagd.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Flags map[string]struct {
			State          string `json:"state"`
			DefaultVariant string `json:"defaultVariant"`
		} `json:"flags"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	fl, ok := f.Flags[SelfHostingFlag]
	if !ok || fl.State != "ENABLED" || fl.DefaultVariant != "off" {
		t.Fatalf("flag %s must be defined, ENABLED, default off: %+v", SelfHostingFlag, fl)
	}
}
