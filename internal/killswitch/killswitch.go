// Package killswitch reads the P15 charter kill switches through OpenFeature,
// served by flagd in every environment (ADR-0012). Every playbook step checks it.
package killswitch

import (
	"context"
	"fmt"
	"strings"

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
// Fail-closed: an evaluation error counts as killed, because a factory that
// cannot read its kill switch must not keep landing code.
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
	v, err := c.client.BooleanValue(ctx, SelfHostingFlag, true, openfeature.EvaluationContext{})
	if err != nil {
		return true, fmt.Sprintf("flag %s unreadable (fail-closed)", SelfHostingFlag), err
	}
	if v {
		return true, "flag " + SelfHostingFlag + " is on", nil
	}
	return false, "", nil
}

// Killed returns (true, reason, nil) when the global or class flag is on.
func (c *OpenFeatureChecker) Killed(ctx context.Context, workClass string) (bool, string, error) {
	for _, key := range []string{GlobalFlag, ClassFlag(workClass)} {
		v, err := c.client.BooleanValue(ctx, key, true, openfeature.EvaluationContext{})
		if err != nil {
			return true, fmt.Sprintf("flag %s unreadable (fail-closed)", key), err
		}
		if v {
			return true, "flag " + key + " is on", nil
		}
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
