package wocompile

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Scenario is one `### S<issue>-<n>: title` block of a spec.
type Scenario struct {
	ID, Title, Given, When, Then, Level string
}

// Spec is the part of a spec file the compiler needs.
type Spec struct {
	Status        string
	OpenQuestions bool
	Scenarios     []Scenario
}

var (
	statusRe   = regexp.MustCompile(`(?m)^\|\s*Status\s*\|\s*([^|]*?)\s*\|`)
	headingRe  = regexp.MustCompile(`^##\s+(.*?)\s*$`)
	scenarioRe = regexp.MustCompile(`^###\s+(S(\d+)-(\d+)):\s*(.+?)\s*$`)
	clauseRe   = regexp.MustCompile(`^[-*]\s+\*\*(Given|When|Then|Test level)(:)?\*\*(:)?\s*(.*)$`)
	noneRe     = regexp.MustCompile(`(?i)^[-*]?\s*(none|n/a|no open questions)\.?$`)
)

// ParseSpec reads status, open questions and scenarios. It refuses a spec with
// no Scenarios section, no scenarios, scenarios of another issue, or a scenario
// missing a Given, When, Then or Test level.
func ParseSpec(text string, issue int) (Spec, error) {
	var sp Spec
	if m := statusRe.FindStringSubmatch(text); m != nil {
		sp.Status = m[1]
	}
	section := ""
	var cur *Scenario
	var field *string
	hasSection := false
	flush := func() { cur, field = nil, nil }
	for _, ln := range strings.Split(text, "\n") {
		if m := headingRe.FindStringSubmatch(ln); m != nil {
			flush()
			section = strings.ToLower(m[1])
			if section == "scenarios" {
				hasSection = true
			}
			continue
		}
		switch {
		case strings.HasPrefix(section, "open questions"):
			t := strings.TrimSpace(ln)
			if t != "" && !noneRe.MatchString(t) && !strings.HasPrefix(t, "<!--") {
				sp.OpenQuestions = true
			}
		case section == "scenarios":
			if m := scenarioRe.FindStringSubmatch(ln); m != nil {
				flush()
				if fmt.Sprint(issue) != m[2] {
					return sp, fmt.Errorf("scenario %s belongs to another issue than #%d", m[1], issue)
				}
				sp.Scenarios = append(sp.Scenarios, Scenario{ID: m[1], Title: m[4]})
				cur = &sp.Scenarios[len(sp.Scenarios)-1]
				continue
			}
			if strings.HasPrefix(ln, "###") {
				flush()
				continue
			}
			if cur == nil {
				continue
			}
			if m := clauseRe.FindStringSubmatch(ln); m != nil {
				switch m[1] {
				case "Given":
					field = &cur.Given
				case "When":
					field = &cur.When
				case "Then":
					field = &cur.Then
				default:
					field = &cur.Level
				}
				*field = strings.TrimSpace(m[4])
			} else if t := strings.TrimSpace(ln); field != nil && t != "" {
				*field += " " + t
			}
		}
	}
	if !hasSection {
		return sp, errors.New("spec has no Scenarios section")
	}
	if len(sp.Scenarios) == 0 {
		return sp, errors.New("spec has a Scenarios section but no `### S<issue>-<n>: title` scenarios")
	}
	for _, s := range sp.Scenarios {
		for _, c := range []struct{ name, v string }{{"Given", s.Given}, {"When", s.When}, {"Then", s.Then}, {"Test level", s.Level}} {
			if strings.TrimSpace(c.v) == "" {
				return sp, fmt.Errorf("scenario %s has no %s clause", s.ID, c.name)
			}
		}
	}
	return sp, nil
}

// IssueFromGHJSON parses `gh issue view --json number,title,labels,state`.
func IssueFromGHJSON(raw []byte) (Issue, error) {
	var v struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		State  string `json:"state"`
		Labels []struct {
			Name string `json:"name"`
		} `json:"labels"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return Issue{}, fmt.Errorf("issue JSON: %w", err)
	}
	if v.Number <= 0 {
		return Issue{}, errors.New("issue JSON has no number")
	}
	is := Issue{Number: v.Number, Title: v.Title, State: v.State}
	for _, l := range v.Labels {
		is.Labels = append(is.Labels, l.Name)
	}
	return is, nil
}
