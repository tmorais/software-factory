// Package killswitch reads the P15 charter kill switches through OpenFeature,
// served by flagd in every environment (ADR-0012). Every playbook step checks it.
package killswitch

import (
	"context"
	"fmt"

	"github.com/open-feature/go-sdk/openfeature"
)

// GlobalFlag halts every factory playbook when true.
const GlobalFlag = "factory-kill-global"

// ClassFlag returns the per-class kill flag key, e.g. factory-kill-dependency-upgrade.
func ClassFlag(workClass string) string { return "factory-kill-" + workClass }

// Checker answers whether work of a class must stop now.
type Checker interface {
	Killed(ctx context.Context, workClass string) (bool, string, error)
}

// OpenFeatureChecker evaluates flags with an OpenFeature client.
// Fail-closed: an evaluation error counts as killed, because a factory that
// cannot read its kill switch must not keep landing code.
type OpenFeatureChecker struct {
	client openfeature.IClient
}

// NewOpenFeatureChecker wraps an OpenFeature client.
func NewOpenFeatureChecker(c openfeature.IClient) *OpenFeatureChecker {
	return &OpenFeatureChecker{client: c}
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
	Global  bool
	Classes map[string]bool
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
