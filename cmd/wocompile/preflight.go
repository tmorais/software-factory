package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/killswitch"
)

func preflight(repo string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	data, err := exec.CommandContext(ctx, "gh", "api", "repos/"+killswitch.DefaultSelfRepo+"/commits/main/check-runs?per_page=100").Output()
	if err != nil {
		return fmt.Errorf("read main checks: %w", err)
	}
	if err := checkMain(data); err != nil {
		return err
	}

	flags := []string{killswitch.GlobalFlag}
	if strings.EqualFold(repo, killswitch.DefaultSelfRepo) {
		flags = append(flags, killswitch.SelfHostingFlag)
	}
	for _, key := range flags {
		// flagd Connect v2 preserves explicit false separately from an absent value.
		data, err := exec.CommandContext(ctx, "curl", "-q", "-fsS", "--noproxy", "*", "-H", "Content-Type: application/json", "-d", fmt.Sprintf(`{"flagKey":%q}`, key), "http://127.0.0.1:8013/flagd.evaluation.v2.Service/ResolveBoolean").Output()
		if err != nil {
			return fmt.Errorf("read %s: %w", key, err)
		}
		var flag struct{ Value *bool }
		if json.Unmarshal(data, &flag) != nil || flag.Value == nil {
			return fmt.Errorf("unreadable %s", key)
		}
		if *flag.Value {
			return fmt.Errorf("%s is on", key)
		}
	}
	return nil
}

func checkMain(data []byte) error {
	var result struct {
		Total int              `json:"total_count"`
		Runs  []forge.CheckRun `json:"check_runs"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return fmt.Errorf("decode main checks: %w", err)
	}
	if result.Total != len(result.Runs) {
		return fmt.Errorf("incomplete main checks")
	}
	// The factory main push jobs in .github/workflows/ci.yml.
	for _, name := range []string{"go", "agents", "compose-demo", "images", "egress", "agent-image"} {
		found, skipped := false, false
		for _, run := range result.Runs {
			if run.Name != name {
				continue
			}
			// agent-image runs only on push; other events on the same commit list it as skipped.
			if name == "agent-image" && run.Status == "completed" && run.Conclusion == "skipped" {
				skipped = true
				continue
			}
			if run.Status != "completed" || run.Conclusion != "success" {
				return fmt.Errorf("main check %s is not green (%s %s)", name, run.Status, run.Conclusion)
			}
			found = true
		}
		if !found && skipped {
			return fmt.Errorf("main check %s is not green (completed skipped)", name)
		}
		if !found {
			return fmt.Errorf("missing main check %s", name)
		}
	}
	return nil
}
