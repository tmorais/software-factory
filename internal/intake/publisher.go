package intake

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"time"

	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/playbook"
)

// KillClass is the work class of the intake kill flag (factory-kill-intake).
const KillClass = "intake"

const (
	markerPrefix = "<!-- factory-intake:"

	tickEvery  = 30 * time.Second
	githubTime = 30 * time.Second // shorter than the lease, so one publisher acts at a time
	leaseFor   = 2 * time.Minute
	// listingLag is how long after a create with unknown outcome the issue list may still miss it.
	listingLag = time.Minute
	// sinceMargin is how far before the approval the lookup asks for issues.
	sinceMargin = 24 * time.Hour
	refusedFor  = 5 * time.Minute // back-off after GitHub refuses a create
	purgeEvery  = 24 * time.Hour
)

// Marker is the line that ties an issue to its candidate.
func Marker(id string) string { return markerPrefix + id + " -->" }

// Killer is the part of killswitch.Checker the publisher needs; it fails closed.
type Killer interface {
	Killed(ctx context.Context, workClass string) (bool, string, error)
}

// Issues is the publishing target.
type Issues interface {
	// Find returns the factory's own open or closed issue with marker, updated at or after since.
	Find(ctx context.Context, repo, marker string, since time.Time) (int, bool, error)
	Create(ctx context.Context, repo, title, body string) (int, error)
	Label(ctx context.Context, repo string, n int, label string) error
}

// Kick wakes the background loop.
func (s *Service) Kick() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// Run delivers audit events, publishes approved candidates and purges until ctx ends.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(tickEvery)
	defer t.Stop()
	for {
		if err := s.Tick(ctx); err != nil && ctx.Err() == nil {
			s.Log.WarnContext(ctx, "intake pass failed; retrying", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.kick:
		}
	}
}

// Tick is one pass of the background loop.
func (s *Service) Tick(ctx context.Context) error {
	s.ticking.Lock()
	defer s.ticking.Unlock()
	due, err := s.records(ctx)
	if err != nil {
		return err
	}
	var ids []string
	now := s.now()
	purge := now.Sub(s.lastPurge) >= purgeEvery
	var errs []error
	for _, r := range due {
		if r.State == StateSnoozed && r.Until != nil && !r.Until.After(now) {
			errs = append(errs, s.wake(ctx, r.ID))
		}
		if len(r.Pending) > 0 {
			errs = append(errs, s.flush(ctx, r.ID))
		}
		if r.State == StateApproved {
			ids = append(ids, r.ID)
		}
		if purge && r.ClosedAt != nil && !r.PurgeDone && now.Sub(*r.ClosedAt) >= PurgeAfter {
			errs = append(errs, s.purge(ctx, r.ID))
		}
	}
	for _, id := range ids {
		errs = append(errs, s.publish(ctx, id))
	}
	err = errors.Join(errs...)
	if purge && err == nil {
		s.lastPurge = now
	}
	return err
}

func (s *Service) wake(ctx context.Context, id string) error {
	_, err := s.update(ctx, id, func(r *record) (bool, error) {
		if r.State != StateSnoozed || r.Until == nil || r.Until.After(s.now()) {
			return false, nil
		}
		r.State, r.Until, r.UpdatedAt = StateNew, nil, s.now()
		r.Revision++
		return true, nil
	})
	return err
}

// flush delivers a candidate's unsent audit events in order, removing each once the sink has it.
func (s *Service) flush(ctx context.Context, id string) error {
	for {
		r, err := s.load(ctx, id)
		if err != nil || len(r.Pending) == 0 {
			return err
		}
		ev := r.Pending[0]
		if err := s.Audit.Emit(ctx, ev); err != nil {
			return err
		}
		_, err = s.update(ctx, id, func(r *record) (bool, error) {
			i := slices.IndexFunc(r.Pending, func(p playbook.AuditEvent) bool { return reflect.DeepEqual(p, ev) })
			if i < 0 {
				return false, nil
			}
			r.Pending = slices.Delete(r.Pending, i, i+1)
			return true, nil
		})
		if err != nil {
			return err
		}
	}
}

// flushQuietly delivers right after a change; the loop retries what fails.
func (s *Service) flushQuietly(ctx context.Context, id string) {
	if err := s.flush(ctx, id); err != nil {
		s.Log.WarnContext(ctx, "intake audit event not stored yet", "candidate", id, "err", err)
	}
}

func (s *Service) killed(ctx context.Context) bool {
	killed, reason, err := s.Kill.Killed(ctx, KillClass)
	if killed || err != nil {
		s.Log.InfoContext(ctx, "intake publishing stopped by kill switch", "reason", reason, "err", err)
		s.observe(ctx, "publish", "killed")
		return true
	}
	return false
}

var errBusy = errors.New("candidate is not ready to publish")

// publish creates the issue for one approved candidate, at most once: lease, stored audit event,
// lookup by marker, kill switch, create, record.
func (s *Service) publish(ctx context.Context, id string) error {
	lease := newID("lease-")
	r, err := s.update(ctx, id, func(r *record) (bool, error) {
		now := s.now()
		if r.State != StateApproved || now.Before(r.LeaseTo) || now.Before(r.NotBefore) {
			return false, errBusy
		}
		r.LeaseID, r.LeaseTo = lease, now.Add(leaseFor)
		return true, nil
	})
	if errors.Is(err, errBusy) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() {
		ctx := context.WithoutCancel(ctx)
		if _, err := s.update(ctx, id, func(r *record) (bool, error) {
			if r.LeaseID != lease {
				return false, nil
			}
			r.LeaseID, r.LeaseTo = "", time.Time{}
			return true, nil
		}); err != nil {
			s.Log.WarnContext(ctx, "intake lease not released; it expires", "candidate", id, "err", err)
		}
	}()

	if err := s.flush(ctx, id); err != nil {
		s.observe(ctx, "publish", "audit-unavailable")
		return err
	}
	if s.killed(ctx) || (!r.Attempted.IsZero() && s.now().Sub(r.Attempted) < listingLag) {
		return nil
	}
	a := r.Approval
	gctx, cancel := context.WithTimeout(ctx, githubTime)
	defer cancel()
	marker := Marker(id)
	// One issue per candidate rests on two bounds: an issue that GitHub's list still omits listingLag after an
	// unanswered create can be created twice, and so can one if this host's clock is over sinceMargin ahead of
	// GitHub's, because `since` would then filter it out.
	n, found, err := s.Issues.Find(gctx, a.TargetRepo, marker, a.At.Add(-sinceMargin))
	if err != nil {
		return s.failed(ctx, id, "find", err)
	}
	if !found {
		if s.killed(ctx) { // checked again right before the world changes (invariant 3)
			return nil
		}
		if !s.allowed(a.TargetRepo) { // the list may have changed since the approval
			s.Log.WarnContext(ctx, "intake target is no longer allowed; the candidate stays approved", "candidate", id, "target", a.TargetRepo)
			s.observe(ctx, "publish", "target-not-allowed")
			return nil
		}
		// The last check and the claim are one conditional write: evidence stored before it stops the
		// create, evidence stored after it cannot.
		withdrawn := false
		if _, err := s.update(ctx, id, func(c *record) (bool, error) {
			switch {
			case c.LeaseID != lease || c.State != StateApproved:
				return false, errBusy
			case c.Private: // an earlier claimed create made no issue
				c.Attempted, c.UpdatedAt = time.Time{}, s.now()
				c.Revision++
				s.withdraw(c)
				withdrawn = true
			case c.Revision != r.Revision:
				return false, errBusy
			default:
				withdrawn = false
				c.Attempted = s.now()
			}
			return true, nil
		}); err != nil {
			if errors.Is(err, errBusy) {
				return nil
			}
			return err
		}
		if withdrawn {
			s.flushQuietly(ctx, id)
			return nil
		}
		if n, err = s.Issues.Create(gctx, a.TargetRepo, a.Title, a.Body+"\n\n"+marker); err != nil {
			return s.failed(ctx, id, "create", err)
		}
	}
	if err := s.Issues.Label(gctx, a.TargetRepo, n, a.WorkClass); err != nil {
		s.Log.WarnContext(ctx, "intake issue label not added", "candidate", id, "issue", n, "status", status(err))
	}
	_, err = s.update(ctx, id, func(r *record) (bool, error) {
		if r.State != StateApproved { // evidence may have arrived since; only the state matters
			return false, nil
		}
		now := s.now()
		r.State, r.Issue, r.ClosedAt, r.UpdatedAt = StatePromoted, n, &now, now
		r.Attempted, r.NotBefore = time.Time{}, time.Time{}
		s.event(r, "intake.published", "factory", map[string]string{"action": "publish", "sha256": r.Approval.SHA256})
		return true, nil
	})
	if err != nil {
		return err // the next pass finds the issue by its marker
	}
	s.observe(ctx, "publish", "published")
	s.flushQuietly(ctx, id)
	return nil
}

// status is the only part of a GitHub error that is logged: its body can repeat the request.
func status(err error) int {
	var he *forge.HTTPError
	if errors.As(err, &he) {
		return he.Status
	}
	return 0
}

func (s *Service) failed(ctx context.Context, id, step string, err error) error {
	code := status(err)
	s.observe(ctx, "publish", "failed")
	s.Log.WarnContext(ctx, "intake publish failed; the candidate stays approved", "candidate", id, "step", step, "status", code)
	// Refused, so nothing was created. That includes a redirect, which a write never follows.
	if code >= 300 && code < 500 && code != http.StatusTooManyRequests {
		_, uerr := s.update(ctx, id, func(r *record) (bool, error) {
			r.NotBefore = s.now().Add(refusedFor)
			if step == "create" { // a refused lookup says nothing about an earlier create
				r.Attempted, r.UpdatedAt = time.Time{}, s.now()
				r.Revision++
				s.withdraw(r)
			}
			return true, nil
		})
		return uerr
	}
	return nil
}

// purge removes a closed candidate's raw text, its duplicates' included. IDs, fingerprint and hashes
// stay. It is resumable: PurgeDone is set last.
func (s *Service) purge(ctx context.Context, id string) error {
	strip := func(r *record) {
		r.Title, r.Reason, r.Purged = "", "", true
		if r.Approval != nil {
			r.Approval.Title, r.Approval.Body = "", ""
		}
	}
	r, err := s.update(ctx, id, func(r *record) (bool, error) {
		if r.Purged {
			return false, nil
		}
		strip(r)
		return true, nil
	})
	if err != nil {
		return err
	}
	for _, cid := range append([]string{id}, r.Merged...) {
		if cid != id {
			if _, err := s.update(ctx, cid, func(r *record) (bool, error) { strip(r); return true, nil }); err != nil {
				return err
			}
		}
		err := s.each(ctx, evPart(cid), func(it Item) error {
			var e evidenceDoc
			if err := json.Unmarshal(it.Doc, &e); err != nil {
				return err
			}
			e.Title, e.Raw, e.URL = "", nil, ""
			return s.Store.Write(ctx, item(it.Partition, it.ID, it.Version, e))
		})
		if err != nil {
			return err
		}
	}
	_, err = s.update(ctx, id, func(r *record) (bool, error) {
		r.PurgeDone = true
		attrs := map[string]string{"action": "purge"}
		if r.Approval != nil {
			attrs["sha256"] = r.Approval.SHA256
		}
		s.event(r, "intake.purged", "factory", attrs)
		return true, nil
	})
	if err == nil {
		s.flushQuietly(ctx, id)
	}
	return err
}
