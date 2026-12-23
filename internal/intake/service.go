package intake

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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
	owner = "owner"
	// Store partitions.
	partCands     = "candidate"
	partSigs      = "signal"
	partPrint     = "fingerprint"
	partCaps      = "daily-cap"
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

// evPart is the partition of one candidate's evidence.
func evPart(id string) string { return "evidence/" + id }

// pointer is the document of a signal or fingerprint key.
type pointer struct {
	Candidate string `json:"candidate"`
}

// evidenceDoc is the stored form of Evidence. Text is bytes (base64 in JSON), so its stored size does
// not depend on its content and stays under the engine's 400 KB item limit.
type evidenceDoc struct {
	Evidence
	Raw []byte `json:"raw,omitempty"`
}

func (e Evidence) doc() evidenceDoc {
	raw := []byte(e.Text)
	e.Text = ""
	return evidenceDoc{Evidence: e, Raw: raw}
}

type counter struct {
	N int `json:"n"`
}

// get reads one JSON document into v and returns its version (0 when absent).
func (s *Service) get(ctx context.Context, partition, id string, v any) (int64, error) {
	it, err := s.Store.Get(ctx, partition, id)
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
	v, err := s.get(ctx, partCands, id, &r)
	if err == nil && v == 0 {
		err = ErrNotFound
	}
	r.version = v
	return r, err
}

func item(partition, id string, version int64, doc any) Item {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // <, > and & would take six bytes each against the item limit
	_ = enc.Encode(doc)      // the stored types always marshal
	return Item{Partition: partition, ID: id, Version: version, Doc: bytes.TrimSuffix(b.Bytes(), []byte("\n"))}
}

func (r record) item() Item { return item(partCands, r.ID, r.version, r) }

// retry runs f until it stops losing conditional writes.
func retry(ctx context.Context, f func() error) error {
	var err error
	for i := range writeAttempts {
		if err = f(); !errors.Is(err, ErrConflict) {
			return err
		}
		var jitter [1]byte
		_, _ = rand.Read(jitter[:]) // crypto/rand.Read never fails
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(int(jitter[0])%min(i+1, 20)) * time.Millisecond):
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
	fp := ""
	if in.GroupKey != "" {
		fp = digest(in.TargetRepo, in.Source, in.GroupKey)
	}
	marked := "" // the candidate a repeated signal made private
	err = retry(ctx, func() error {
		marked = ""
		var known pointer
		if v, err := s.get(ctx, partSigs, sig, &known); err != nil {
			return err
		} else if v != 0 {
			id, created = known.Candidate, false
			if !in.Private {
				return nil
			}
			// The same signal again, now private: the mark and any withdrawal go in one write. Private never clears.
			r, err := s.survivor(ctx, known.Candidate)
			if err != nil || r.Private {
				return err
			}
			r.Private, r.UpdatedAt = true, s.now()
			r.Revision++
			s.withdraw(&r)
			s.event(&r, "intake.signal-recorded", owner, map[string]string{"action": "mark-private", "signal": sig})
			marked = r.ID
			return s.Store.Write(ctx, r.item())
		}
		now := s.now()
		var writes []Item
		var r record
		var match pointer
		var fpVersion int64
		if fp != "" {
			var err error
			if fpVersion, err = s.get(ctx, partPrint, fp, &match); err != nil {
				return err
			}
		}
		if fpVersion != 0 {
			var err error
			if r, err = s.survivor(ctx, match.Candidate); err != nil {
				return err
			}
		} else {
			day := in.Source + "/" + now.Format(time.DateOnly)
			var n counter
			v, err := s.get(ctx, partCaps, day, &n)
			if err != nil {
				return err
			}
			if n.N >= MaxNewPerDay {
				return ErrCap
			}
			r.Candidate = Candidate{ID: newID("cand-"), State: StateNew, Source: in.Source, TargetRepo: in.TargetRepo,
				Fingerprint: fp, Title: in.Title, CreatedAt: now}
			writes = append(writes, item(partCaps, day, v, counter{N: n.N + 1}))
			if fp != "" {
				writes = append(writes, item(partPrint, fp, 0, pointer{Candidate: r.ID}))
			}
		}
		r.Revision++
		r.Signals++
		r.UpdatedAt = now
		r.Private = r.Private || in.Private
		s.withdraw(&r)
		if r.State == StateSnoozed {
			r.State, r.Until = StateNew, nil
		}
		s.event(&r, "intake.signal-recorded", owner, map[string]string{"action": "record", "signal": sig})
		if !r.Purged { // a purged candidate counts evidence without keeping text
			writes = append(writes, item(evPart(r.ID), sig, 0, Evidence{Source: in.Source, ExternalID: in.ExternalID,
				Title: in.Title, Text: in.Text, URL: in.URL, At: now}.doc()))
		}
		writes = append(writes, item(partSigs, sig, 0, pointer{Candidate: r.ID}), r.item())
		id, created = r.ID, true
		return s.Store.Write(ctx, writes...)
	})
	if err != nil {
		return "", false, err
	}
	if created {
		s.observe(ctx, "signal", in.Source)
		s.flushQuietly(ctx, id)
	} else if marked != "" {
		s.flushQuietly(ctx, marked)
	}
	return id, created, nil
}

// withdraw discards the approval of a candidate that holds private evidence (S278-22). It does nothing
// while a create may already be on its way (Attempted set): the approval stays so the issue can still
// be recorded, and the publisher withdraws it if that create turns out to have made nothing.
func (s *Service) withdraw(r *record) {
	if !r.Private || r.State != StateApproved || !r.Attempted.IsZero() {
		return
	}
	s.event(r, "intake.approval-withdrawn", "factory", map[string]string{"action": "withdraw", "sha256": r.Approval.SHA256})
	r.State, r.Approval, r.NotBefore = StateNew, nil, time.Time{}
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
		err := s.each(ctx, evPart(cid), func(it Item) error {
			var d evidenceDoc
			if err := json.Unmarshal(it.Doc, &d); err != nil {
				return err
			}
			d.Text = string(d.Raw)
			out = append(out, d.Evidence)
			return nil
		})
		if err != nil {
			return Candidate{}, nil, err
		}
	}
	slices.SortStableFunc(out, func(a, b Evidence) int { return b.At.Compare(a.At) })
	return r.Candidate, out, nil
}

// each visits every item of a partition.
func (s *Service) each(ctx context.Context, partition string, f func(Item) error) error {
	after := ""
	for {
		items, err := s.Store.List(ctx, partition, after, MaxLimit)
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
		after = items[len(items)-1].ID
	}
}

// records reads every candidate. The ADR's volume (about 100 signals a week) makes this cheaper
// than an index that would lag behind writes.
func (s *Service) records(ctx context.Context) (out []record, err error) {
	err = s.each(ctx, partCands, func(it Item) error {
		var r record
		if err := json.Unmarshal(it.Doc, &r); err != nil {
			return err
		}
		r.version = it.Version
		out = append(out, r)
		return nil
	})
	return out, err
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
	all, err := s.records(ctx)
	if err != nil {
		return nil, "", err
	}
	key := func(c Candidate) string { return order(c.UpdatedAt, c.ID) }
	slices.SortFunc(all, func(a, b record) int { return strings.Compare(key(b.Candidate), key(a.Candidate)) })
	out = []Candidate{}
	for _, r := range all {
		if (state != "" && r.State != state) || (len(raw) > 0 && key(r.Candidate) >= string(raw)) {
			continue
		}
		if len(out) == limit {
			return out, base64.RawURLEncoding.EncodeToString([]byte(key(out[limit-1]))), nil
		}
		out = append(out, r.Candidate)
	}
	return out, "", nil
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

// allowed reports whether repo may receive issues.
func (s *Service) allowed(repo string) bool {
	return slices.ContainsFunc(s.Targets, func(t string) bool { return strings.EqualFold(t, repo) })
}

// dropInvisible is a strings.Map function that removes runes with no glyph of their own.
func dropInvisible(c rune) rune {
	if unicode.In(c, unicode.Cf, unicode.Mn, unicode.Me, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) {
		return -1
	}
	return c
}

// joinsEmoji reports whether the zero-width joiner at i sits between two emoji.
func joinsEmoji(r []rune, i int) bool {
	return r[i] == '\u200d' && i > 0 && i+1 < len(r) && unicode.Is(unicode.So, r[i+1]) &&
		(unicode.In(r[i-1], unicode.So, unicode.Sk) || r[i-1] == '\ufe0f')
}

// selectsEmoji reports whether the U+FE0F at i follows an emoji, or a keycap's digit or sign.
func selectsEmoji(r []rune, i int) bool {
	if i == 0 {
		return false
	}
	p := r[i-1]
	if strings.ContainsRune("0123456789#*", p) {
		return i+1 < len(r) && r[i+1] == '\u20e3'
	}
	// The listed ones are emoji that Unicode does not class as "other symbol".
	return p != '\u2800' && unicode.Is(unicode.So, p) ||
		strings.ContainsRune("\u203c\u2049\u2139\u2194\u2934\u2935\u25fb\u25fc\u25fd\u25fe\u3030\u303d", p)
}

// hiddenRune finds the first character of text that the owner would not see as written: controls (a carriage
// return outside CRLF included), format characters, line and paragraph separators, private-use and unassigned
// code points, and invisible ones. It returns the rule and the code point and position, never any text.
func hiddenRune(field, text string) (rule, at string) {
	r := []rune(text)
	line, column := 1, 0
	for i, c := range r {
		column++
		switch {
		case c == '\n':
			line, column = line+1, 0
			continue
		case c == '\t', c == '\r' && i+1 < len(r) && r[i+1] == '\n', joinsEmoji(r, i), c == '\ufe0f' && selectsEmoji(r, i):
			continue
		case unicode.IsControl(c):
			rule = "control-characters"
		case unicode.Is(unicode.Cf, c):
			rule = "format-characters"
		case !unicode.IsGraphic(c), c == '\u2800',
			unicode.In(c, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector):
			rule = "invisible-characters"
		default:
			continue
		}
		if field == "body" {
			field = fmt.Sprintf("body line %d", line)
		}
		return rule, fmt.Sprintf("U+%04X at %s column %d", c, field, column)
	}
	return "", ""
}

// publishable applies the content and target rules to approved text.
func (s *Service) publishable(d Decision) error {
	if !s.allowed(d.TargetRepo) {
		return RejectedError{Rule: "target-allow-list"}
	}
	text := d.Title + "\n" + d.Body
	// Scanned as written and without the runes a reader cannot see, which could otherwise split a secret.
	for _, t := range []string{text, strings.Map(dropInvisible, text)} {
		if rule := secretscan.Match(t); rule != "" {
			return RejectedError{Rule: rule}
		}
	}
	for _, f := range [][2]string{{"title", d.Title}, {"body", d.Body}} {
		if rule, at := hiddenRune(f[0], f[1]); rule != "" {
			return RejectedError{Rule: rule, At: at}
		}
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
			s.withdraw(&into)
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
