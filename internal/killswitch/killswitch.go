// Package killswitch reads the P15 charter kill switches through OpenFeature,
// served by flagd in every environment (ADR-0012). Every playbook step checks it.
package killswitch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strings"
	"time"

	"github.com/open-feature/go-sdk/openfeature"
)

// GlobalFlag halts every factory playbook when true.
const GlobalFlag = "factory-kill-global"

// ClassFlag returns the per-class kill flag key, e.g. factory-kill-dependency-upgrade.
func ClassFlag(workClass string) string { return "factory-kill-" + workClass }

// SelfHostingFlag halts Work Orders whose target.repo is the factory's own repo (spec 71, ADR-0012).
const SelfHostingFlag = "factory-kill-self-hosting"

// DefaultSelfRepo is the repo whose Work Orders the self-hosting flag governs.
const DefaultSelfRepo = "tmorais/software-factory"

// checkTimeout bounds one whole Killed or KilledForRepo call (spec 225).
const checkTimeout = time.Second

// errProviderPanic stands in for the panic value, which may hold anything and is never repeated (spec 228).
var errProviderPanic = errors.New("flag provider panicked")

// TargetChecker is an optional Checker extension: a kill check scoped to the target repo.
// It answers false for repos it does not govern and fails closed for the ones it does.
type TargetChecker interface {
	KilledForRepo(ctx context.Context, repo string) (bool, string, error)
}

// Checker answers whether work of a class must stop now.
type Checker interface {
	Killed(ctx context.Context, workClass string) (bool, string, error)
}

// OpenFeatureChecker evaluates flags with an OpenFeature client.
// Fail-closed: an evaluation error, or no answer within checkTimeout, counts as
// killed, because a factory that cannot read its kill switch must not keep landing code.
type OpenFeatureChecker struct {
	client   openfeature.IClient
	selfRepo string
}

// NewOpenFeatureChecker wraps an OpenFeature client.
func NewOpenFeatureChecker(c openfeature.IClient) *OpenFeatureChecker {
	return &OpenFeatureChecker{client: c, selfRepo: DefaultSelfRepo}
}

// WithSelfRepo sets the repo governed by SelfHostingFlag (default DefaultSelfRepo). Empty keeps the default.
func (c *OpenFeatureChecker) WithSelfRepo(repo string) *OpenFeatureChecker {
	if repo != "" {
		c.selfRepo = repo
	}
	return c
}

// KilledForRepo evaluates SelfHostingFlag only when repo is the self repo. A missing or
// unreadable flag counts as killed (fail closed, invariant 3).
func (c *OpenFeatureChecker) KilledForRepo(ctx context.Context, repo string) (bool, string, error) {
	if !strings.EqualFold(repo, c.selfRepo) {
		return false, "", nil
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	return c.read(ctx, SelfHostingFlag)
}

// Killed returns (true, reason, nil) when the global or class flag is on.
func (c *OpenFeatureChecker) Killed(ctx context.Context, workClass string) (bool, string, error) {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	for _, key := range []string{GlobalFlag, ClassFlag(workClass)} {
		if killed, reason, err := c.read(ctx, key); killed {
			return true, reason, err
		}
	}
	return false, "", nil
}

// read evaluates one kill flag, failing closed. It returns when ctx ends even if the provider
// ignores ctx; the abandoned evaluation ends on its own and its result is dropped. An ended ctx
// wins over an answer, so a cancelled caller is never told "not killed". A panicking provider
// is recovered and counts as an error: the SDK does not recover it (spec 228).
func (c *OpenFeatureChecker) read(ctx context.Context, key string) (bool, string, error) {
	type result struct {
		on  bool
		err error
	}
	done := make(chan result, 1)
	go func() {
		defer func() {
			if recover() != nil {
				slog.ErrorContext(ctx, "kill flag evaluation panicked", "flag", key, "stack", string(debug.Stack()))
				done <- result{err: errProviderPanic}
			}
		}()
		on, err := c.client.BooleanValue(ctx, key, true, openfeature.EvaluationContext{})
		done <- result{on, err}
	}()
	var r result
	select {
	case r = <-done:
	case <-ctx.Done():
	}
	if err := ctx.Err(); err != nil {
		r.err = err
	}
	if r.err != nil {
		return true, fmt.Sprintf("flag %s unreadable (fail-closed)", key), r.err
	}
	if r.on {
		return true, "flag " + key + " is on", nil
	}
	return false, "", nil
}

// Static is a fixed Checker for tests and offline dev.
type Static struct {
	Global      bool
	Classes     map[string]bool
	SelfHosting bool   // SelfHostingFlag is on
	SelfRepo    string // defaults to DefaultSelfRepo
}

// KilledForRepo reports SelfHostingFlag for the self repo only.
func (s Static) KilledForRepo(_ context.Context, repo string) (bool, string, error) {
	self := s.SelfRepo
	if self == "" {
		self = DefaultSelfRepo
	}
	if strings.EqualFold(repo, self) && s.SelfHosting {
		return true, "flag " + SelfHostingFlag + " is on", nil
	}
	return false, "", nil
}

func (s Static) Killed(_ context.Context, workClass string) (bool, string, error) {
	if s.Global {
		return true, "flag " + GlobalFlag + " is on", nil
	}
	if s.Classes[workClass] {
		return true, "flag " + ClassFlag(workClass) + " is on", nil
	}
	return false, "", nil
}
