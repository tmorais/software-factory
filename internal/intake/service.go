package intake

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	mrand "math/rand/v2"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/secretscan"
	"github.com/tmorais/software-factory/internal/workorder"
)

const (
	owner         = "owner"
	indexCands    = "candidates"
	writeAttempts = 100
)

var (
	idRE   = regexp.MustCompile(`^cand-[0-9a-f]{16}$`)
	repoRE = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}/[A-Za-z0-9_.-]{1,100}$`)
)

// ValidID reports whether id has the shape of a candidate ID.
func ValidID(id string) bool { return idRE.MatchString(id) }

// Service applies the state rules over a Store and publishes approved candidates (publisher.go).
type Service struct {
	Store   Store
	Audit   playbook.AuditSink
	Kill    Killer
	Issues  Issues
	Targets []string // repos that may receive issues
	Log     *slog.Logger
	Now     func() time.Time
	// Observe, when set, counts events: ("signal", source), ("decision", action), ("publish", result).
	Observe func(ctx context.Context, kind, label string)

	kick      chan struct{}
	ticking   sync.Mutex // guards lastPurge
	lastPurge time.Time
}

// New returns a Service. Audit, Kill and Issues are required to publish.
func New(store Store, audit playbook.AuditSink, kill Killer, issues Issues, targets []string, log *slog.Logger) *Service {
	return &Service{Store: store, Audit: audit, Kill: kill, Issues: issues, Targets: targets, Log: log,
		Now: time.Now, kick: make(chan struct{}, 1)}
}

func (s *Service) now() time.Time { return s.Now().UTC() }

func (s *Service) observe(ctx context.Context, kind, label string) {
	if s.Observe != nil {
		s.Observe(ctx, kind, label)
	}
}

func digest(parts ...string) string {
	b, _ := json.Marshal(parts) // unambiguous separation of user-supplied values
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func order(t time.Time, id string) string {
	return t.UTC().Format("2006-01-02T15:04:05.000000000Z") + "/" + id
}

func candKey(id string) string { return "cand/" + id }
func evIndex(id string) string { return "ev/" + id }

// pointer is the document of a signal or fingerprint key.
type pointer struct {
	Candidate string `json:"candidate"`
}

type counter struct {
	N int `json:"n"`
}

// get reads the JSON document at key into v and returns its version (0 when absent).
func (s *Service) get(ctx context.Context, key string, v any) (int64, error) {
	it, err := s.Store.Get(ctx, key)
	if errors.Is(err, ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return it.Version, json.Unmarshal(it.Doc, v)
}

func (s *Service) load(ctx context.Context, id string) (record, error) {
	var r record
	v, err := s.get(ctx, candKey(id), &r)
	if err == nil && v == 0 {
		err = ErrNotFound
	}
	r.version = v
	return r, err
}

func item(key string, version int64, doc any) Item {
	b, _ := json.Marshal(doc)
	return Item{Key: key, Version: version, Doc: b}
}

func (r record) item() Item {
	it := item(candKey(r.ID), r.version, r)
	it.Index, it.Order = indexCands, order(r.UpdatedAt, r.ID)
	return it
}

// retry runs f until it stops losing conditional writes.
func retry(ctx context.Context, f func() error) error {
	var err error
	for i := range writeAttempts {
		if err = f(); !errors.Is(err, ErrConflict) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(mrand.IntN(min(i+1, 20))) * time.Millisecond):
		}
	}
	return err
}

// update applies f to the current record and stores it; f returning false changes nothing.
func (s *Service) update(ctx context.Context, id string, f func(*record) (bool, error)) (out record, err error) {
	err = retry(ctx, func() error {
		r, err := s.load(ctx, id)
		if err != nil {
			return err
		}
		ok, err := f(&r)
		out = r
		if err != nil || !ok {
			return err
		}
		if err := s.Store.Write(ctx, r.item()); err != nil {
			return err
		}
		out.version++
		return nil
	})
	return out, err
}

func (s *Service) event(r *record, typ, actor string, attrs map[string]string) {
	a := map[string]string{"candidate": r.ID, "actor": actor, "revision": strconv.Itoa(r.Revision)}
	for k, v := range attrs {
		a[k] = v
	}
	// At is stored with the event, so a repeated delivery is byte-identical and the sink ignores it.
	r.Pending = append(r.Pending, playbook.AuditEvent{Type: typ, At: s.now(), Attrs: a})
}

func oneLine(s string) bool {
	return s != "" && s == strings.TrimSpace(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

func checkSignal(in Signal) error {
	switch {
	case in.Source != SourceManual:
		return InvalidError("source must be manual")
	case !oneLine(in.ExternalID) || len(in.ExternalID) > maxName:
		return InvalidError("external_id must be one line of at most 256 bytes")
	case !repoRE.MatchString(in.TargetRepo):
		return InvalidError("target_repo must be owner/name")
	case !oneLine(in.Title) || len(in.Title) > maxName:
		return InvalidError("title must be one line of at most 256 bytes")
	case strings.TrimSpace(in.Text) == "":
		return InvalidError("text is required")
	case len(in.Text) > MaxText:
		return ErrTooLarge
	case len(in.GroupKey) > maxName:
		return InvalidError("group_key is too long")
	}
	if in.URL != "" {
		u, err := url.Parse(in.URL)
		if err != nil || len(in.URL) > maxURL || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return InvalidError("url must be an http or https URL")
		}
	}
	return nil
}

// Record stores a signal and returns its candidate; created is false when the signal was already known.
func (s *Service) Record(ctx context.Context, in Signal) (id string, created bool, err error) {
	if err := checkSignal(in); err != nil {
		return "", false, err
	}
	sig := digest(in.Source, in.ExternalID)
	sigKey := "sig/" + sig
	fp := ""
	if in.GroupKey != "" {
		fp = digest(in.TargetRepo, in.Source, in.GroupKey)
	}
	err = retry(ctx, func() error {
		var known pointer
		if v, err := s.get(ctx, sigKey, &known); err != nil {
			return err
		} else if v != 0 {
			id, created = known.Candidate, false
			return nil
		}
		now := s.now()
		var writes []Item
		var r record
		var match pointer
		var fpVersion int64
		if fp != "" {
			var err error
			if fpVersion, err = s.get(ctx, "fp/"+fp, &match); err != nil {
				return err
			}
		}
		if fpVersion != 0 {
			var err error
			if r, err = s.survivor(ctx, match.Candidate); err != nil {
				return err
			}
		} else {
			capKey := "cap/" + in.Source + "/" + now.Format(time.DateOnly)
			var n counter
			v, err := s.get(ctx, capKey, &n)
			if err != nil {
				return err
			}
			if n.N >= MaxNewPerDay {
				return ErrCap
			}
			r.Candidate = Candidate{ID: newID("cand-"), State: StateNew, Source: in.Source, TargetRepo: in.TargetRepo,
				Fingerprint: fp, Title: in.Title, CreatedAt: now}
			writes = append(writes, item(capKey, v, counter{N: n.N + 1}))
			if fp != "" {
				writes = append(writes, item("fp/"+fp, 0, pointer{Candidate: r.ID}))
			}
		}
		r.Revision++
		r.Signals++
		r.UpdatedAt = now
		r.Private = r.Private || in.Private
		if r.State == StateSnoozed {
			r.State, r.Until = StateNew, nil
		}
		s.event(&r, "intake.signal-recorded", owner, map[string]string{"action": "record", "signal": sig})
		if !r.Purged { // a purged candidate counts evidence without keeping text
			ev := item("ev/"+r.ID+"/"+sig, 0, Evidence{Source: in.Source, ExternalID: in.ExternalID, Title: in.Title,
				Text: in.Text, URL: in.URL, At: now})
			ev.Index, ev.Order = evIndex(r.ID), order(now, sig)
			writes = append(writes, ev)
		}
		writes = append(writes, item(sigKey, 0, pointer{Candidate: r.ID}), r.item())
		id, created = r.ID, true
		return s.Store.Write(ctx, writes...)
	})
	if err != nil {
		return "", false, err
	}
	if created {
		s.observe(ctx, "signal", in.Source)
		s.flushQuietly(ctx, id)
	}
	return id, created, nil
}

// survivor follows duplicate_of to the candidate that holds the evidence now.
func (s *Service) survivor(ctx context.Context, id string) (record, error) {
	for range MaxLimit {
		r, err := s.load(ctx, id)
		if err != nil || r.State != StateDuplicate {
			return r, err
		}
		id = r.DuplicateOf
	}
	return record{}, fmt.Errorf("duplicate chain of %s is too long", id)
}

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

// Get returns a candidate and its evidence, its duplicates' included, newest first.
func (s *Service) Get(ctx context.Context, id string) (Candidate, []Evidence, error) {
	if !ValidID(id) {
		return Candidate{}, nil, ErrNotFound
	}
	r, err := s.load(ctx, id)
	if err != nil {
		return Candidate{}, nil, err
	}
	out := []Evidence{}
	for _, cid := range append([]string{id}, r.Merged...) {
		err := s.each(ctx, evIndex(cid), func(it Item) error {
			var e Evidence
			if err := json.Unmarshal(it.Doc, &e); err != nil {
				return err
			}
			out = append(out, e)
			return nil
		})
		if err != nil {
			return Candidate{}, nil, err
		}
	}
	slices.SortStableFunc(out, func(a, b Evidence) int { return b.At.Compare(a.At) })
	return r.Candidate, out, nil
}

// each visits every item of an index.
func (s *Service) each(ctx context.Context, index string, f func(Item) error) error {
	before := ""
	for {
		items, err := s.Store.List(ctx, index, before, MaxLimit)
		if err != nil {
			return err
		}
		for _, it := range items {
			if err := f(it); err != nil {
				return err
			}
		}
		if len(items) < MaxLimit {
			return nil
		}
		before = items[len(items)-1].Order
	}
}

// List returns candidates, newest update first. next is empty on the last page.
func (s *Service) List(ctx context.Context, state State, limit int, cursor string) (out []Candidate, next string, err error) {
	if state != "" && !slices.Contains(States, state) {
		return nil, "", InvalidError("unknown state")
	}
	if limit == 0 {
		limit = DefaultLimit
	}
	if limit < 1 || limit > MaxLimit {
		return nil, "", InvalidError("limit must be 1.." + strconv.Itoa(MaxLimit))
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return nil, "", InvalidError("malformed cursor")
	}
	before, out := string(raw), []Candidate{}
	last := ""
	for {
		items, err := s.Store.List(ctx, indexCands, before, MaxLimit)
		if err != nil {
			return nil, "", err
		}
		for _, it := range items {
			var r record
			if err := json.Unmarshal(it.Doc, &r); err != nil {
				return nil, "", err
			}
			if state != "" && r.State != state {
				continue
			}
			if len(out) == limit {
				return out, base64.RawURLEncoding.EncodeToString([]byte(last)), nil
			}
			out, last = append(out, r.Candidate), it.Order
		}
		if len(items) < MaxLimit {
			return out, "", nil
		}
		before = items[len(items)-1].Order
	}
}

// check validates what can be judged without the candidate.
func (s *Service) check(id string, d Decision, now time.Time) (until time.Time, err error) {
	if d.Revision < 1 {
		return until, InvalidError("revision is required")
	}
	switch d.Action {
	case ActionApprove:
		if len(d.Title) > MaxText || len(d.Body) > MaxText {
			return until, ErrTooLarge
		}
		if !oneLine(d.Title) || len(d.Title) > maxName || strings.TrimSpace(d.Body) == "" {
			return until, InvalidError("approve needs a one-line title of at most 256 bytes and a body")
		}
		if _, ok := workorder.MaxAutonomy[workorder.WorkClass(d.WorkClass)]; !ok {
			return until, InvalidError("unknown work_class")
		}
		if !repoRE.MatchString(d.TargetRepo) {
			return until, InvalidError("target_repo must be owner/name")
		}
	case ActionDecline, ActionNeedsInfo:
		if len(d.Reason) > MaxText {
			return until, ErrTooLarge
		}
		if strings.TrimSpace(d.Reason) == "" || len(d.Reason) > maxReason {
			return until, InvalidError("reason of at most 2000 bytes is required")
		}
	case ActionSnooze:
		if until, err = time.Parse(time.RFC3339, d.Until); err != nil || !until.After(now) {
			return until, InvalidError("until must be a future RFC 3339 time")
		}
	case ActionDuplicate:
		if !ValidID(d.Of) || d.Of == id {
			return until, InvalidError("of must name another candidate")
		}
	default:
		return until, InvalidError("unknown action")
	}
	return until, nil
}

// publishable applies the content and target rules to approved text.
func (s *Service) publishable(d Decision) error {
	if !slices.ContainsFunc(s.Targets, func(t string) bool { return strings.EqualFold(t, d.TargetRepo) }) {
		return RejectedError{Rule: "target-allow-list"}
	}
	text := d.Title + "\n" + d.Body
	if rule := secretscan.Match(text); rule != "" {
		return RejectedError{Rule: rule}
	}
	if strings.Contains(text, markerPrefix) {
		return RejectedError{Rule: "intake-marker"}
	}
	if len(d.Body) > maxIssueBody {
		return RejectedError{Rule: "issue-body-limit"}
	}
	return nil
}

// Decide applies the owner's decision. Approval only records it; the publisher acts on it.
func (s *Service) Decide(ctx context.Context, id string, d Decision) (Candidate, error) {
	if !ValidID(id) {
		return Candidate{}, ErrNotFound
	}
	until, err := s.check(id, d, s.now())
	if err != nil {
		return Candidate{}, err
	}
	var out record
	err = retry(ctx, func() error {
		r, err := s.load(ctx, id)
		if err != nil {
			return err
		}
		if r.Revision != d.Revision {
			return ErrStale
		}
		if !r.State.open() {
			return ErrState
		}
		now := s.now()
		r.Revision++
		r.UpdatedAt = now
		r.Until, r.Reason = nil, ""
		attrs := map[string]string{"action": d.Action}
		var writes []Item
		switch d.Action {
		case ActionApprove:
			if r.Private {
				return ErrPrivate
			}
			if err := s.publishable(d); err != nil {
				return err
			}
			r.State = StateApproved
			r.Approval = &Approval{Title: d.Title, Body: d.Body, WorkClass: d.WorkClass, TargetRepo: d.TargetRepo,
				SHA256: digest(d.Title, d.Body), At: now}
			attrs["sha256"] = r.Approval.SHA256
		case ActionDecline:
			r.State, r.Reason, r.ClosedAt = StateDeclined, d.Reason, &now
		case ActionNeedsInfo:
			r.State, r.Reason = StateNeedsInfo, d.Reason
		case ActionSnooze:
			r.State, r.Until = StateSnoozed, &until
		case ActionDuplicate:
			into, err := s.load(ctx, d.Of)
			if err != nil {
				return err
			}
			// A duplicate cannot be a target, so chains have no cycle; a purged one would keep this text forever.
			if into.State == StateDuplicate || into.Purged {
				return ErrState
			}
			into.Merged = append(append(into.Merged, r.ID), r.Merged...)
			into.Signals += r.Signals
			into.Private = into.Private || r.Private
			into.Revision++
			into.UpdatedAt = now
			r.State, r.DuplicateOf, r.Merged = StateDuplicate, into.ID, nil
			writes = append(writes, into.item())
		}
		s.event(&r, "intake.decided", owner, attrs)
		out = r
		return s.Store.Write(ctx, append(writes, r.item())...)
	})
	if err != nil {
		return Candidate{}, err
	}
	s.observe(ctx, "decision", d.Action)
	if out.State == StateApproved {
		s.Kick() // the background loop stores the event, then publishes
	} else {
		s.flushQuietly(ctx, id)
	}
	return out.Candidate, nil
}
