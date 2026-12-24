package intake_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/intake"
	"github.com/tmorais/software-factory/internal/intake/intaketest"
)

func approve(t *testing.T, e intaketest.Env, id, body string) error {
	t.Helper()
	c, _ := e.Candidate(t, id)
	d := intaketest.Approval()
	d.Body, d.Revision = body, c.Revision
	_, err := e.Decide(context.Background(), id, d)
	return err
}

func TestInvisibleFormatCharactersAreRejected(t *testing.T) { // spec: S278-25
	e := intaketest.NewEnv(intake.NewMemory(), nil)
	id := e.Record(t, intaketest.Signal("e1", ""))
	var rejected intake.RejectedError
	for name, body := range map[string]string{
		"bidi override":     "see \u202egnp.exe",
		"bidi isolate":      "a \u2066b\u2069",
		"zero width space":  "a\u200bb",
		"joiner in a word":  "ad\u200dmin",
		"joiner at the end": "👩\u200d",
		"byte order mark":   "\ufeffa",
		"tag characters":    "hello\U000e0041\U000e0042",
		"soft hyphen":       "ex\u00adport",
	} {
		require.ErrorAs(t, approve(t, e, id, body), &rejected, name)
		require.Equal(t, "format-characters", rejected.Rule, name)
	}

	// A secret split by something invisible is still reported as a secret, format character or not.
	for _, splitter := range []string{"\u200b", "\u200d", "\ufe0f", "\u034f"} {
		require.ErrorAs(t, approve(t, e, id, "key AKIA"+splitter+strings.Repeat("A", 16)), &rejected)
		require.NotEqual(t, "format-characters", rejected.Rule)
	}

	require.NoError(t, approve(t, e, id, "ship it 👩\u200d💻 🏳\ufe0f\u200d🌈 🧑🏽\u200d🚀 ação"))
}

// TestRedirectedCreateStaysInTheTarget: GitHub answering a create with a redirect creates nothing and
// is retried later, without a second repository ever receiving the text.
func TestRedirectedCreateStaysInTheTarget(t *testing.T) { // spec: S278-26
	gh := &fakeGitHub{}
	moved, elsewhere := true, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/elsewhere"):
			elsewhere++
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"number":1}`))
		case r.Method == http.MethodPost && moved:
			http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
		default:
			gh.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	e := intaketest.NewEnv(intake.NewMemory(),
		&intake.GitHubIssues{GH: forge.GitHub{Base: srv.URL, Tokens: forge.StaticToken("test")}})
	id := approved(t, e)

	require.NoError(t, e.Tick(context.Background()))
	require.Zero(t, elsewhere)
	requireState(t, e, id, intake.StateApproved, 0)

	moved = false
	e.Clock.Advance(time.Hour)
	require.NoError(t, e.Tick(context.Background()))
	requireState(t, e, id, intake.StatePromoted, 1)
	_, posts := gh.snapshot()
	require.Equal(t, 1, posts)
}

// TestLookupToleratesAHostClockAhead: the lookup asks GitHub for issues updated since well before the
// approval, so an issue stamped by a GitHub clock hours behind the host's is still found.
func TestLookupToleratesAHostClockAhead(t *testing.T) { // spec: S278-7
	gh := &fakeGitHub{}
	e := intaketest.NewEnv(intake.NewMemory(), gh.client(t))
	gh.updated = e.Clock.Now().Add(-23 * time.Hour)
	id := approved(t, e)
	gh.issues = []issue{{Number: 1, Body: intake.Marker(id), User: map[string]string{"login": appLogin}}}

	require.NoError(t, e.Tick(context.Background()))
	requireState(t, e, id, intake.StatePromoted, 1)
	_, posts := gh.snapshot()
	require.Zero(t, posts)
}

// spec: S278-25
func TestHiddenCharactersAreRejected(t *testing.T) {
	e := intaketest.NewEnv(intake.NewMemory(), nil)
	id := e.Record(t, intaketest.Signal("e1", ""))
	for name, r := range map[string]rune{
		"lone carriage return": '\r', "line separator": '\u2028', "paragraph separator": '\u2029',
		"private use": '\ue000', "private use plane 15": '\U000f0000', "unassigned": '\u0378',
		"noncharacter": '\ufffe', "text variation selector": '\ufe0e', "variation selector 1": '\ufe00',
		"supplementary variation selector": '\U000e0100', "mongolian variation selector": '\u180b',
		"grapheme joiner": '\u034f', "hangul choseong filler": '\u115f', "hangul jungseong filler": '\u1160',
		"hangul filler": '\u3164', "halfwidth hangul filler": '\uffa0', "braille blank": '\u2800',
		"khmer inherent vowel": '\u17b4',
	} {
		var rejected intake.RejectedError
		require.ErrorAs(t, approve(t, e, id, "first\nse SECRETWORD "+string(r)+" tail"), &rejected, name)
		require.Contains(t, rejected.Error(), fmt.Sprintf("U+%04X at body line 2 column 15", r), name)
		require.NotContains(t, rejected.Error(), "SECRETWORD", name)
	}
	var rejected intake.RejectedError
	for name, body := range map[string]string{
		"selector after a letter": "a\ufe0f", "selector at the start": "\ufe0f x",
		"two selectors": "\u2764\ufe0f\ufe0f", "digit selector without keycap": "1\ufe0f",
	} {
		require.ErrorAs(t, approve(t, e, id, body), &rejected, name)
	}
	c, _ := e.Candidate(t, id)
	d := intaketest.Approval()
	d.Title, d.Revision = "Fix\u2028it", c.Revision
	_, err := e.Decide(context.Background(), id, d)
	require.ErrorContains(t, err, "U+2028 at title column 4")
}

// spec: S278-25
func TestOrdinaryTextAndEmojiAreAccepted(t *testing.T) {
	for name, body := range map[string]string{
		"CRLF": "one\r\ntwo", "tab": "a\tb", "accents, decomposed": "ac\u0327a\u0303o",
		"HTML comment": "shown <!-- also published -->", "plain emoji": "🎉🚀✅",
		"emoji with selector": "❤\ufe0f ⚠\ufe0f ©\ufe0f ‼\ufe0f ⁉\ufe0f ℹ\ufe0f ↔\ufe0f ⤴\ufe0f ◼\ufe0f 〰\ufe0f 〽\ufe0f",
		"keycaps":             "1\ufe0f\u20e3 #\ufe0f\u20e3 *\ufe0f\u20e3",
		"joined":              "👩\u200d💻 👨\u200d👩\u200d👧 🏳\ufe0f\u200d🌈 🧑🏽\u200d🚀 🚶\u200d➡\ufe0f ❤\ufe0f\u200d🔥",
		"flags and skin tone": "🇧🇷 👍🏽",
	} {
		t.Run(name, func(t *testing.T) {
			e := intaketest.NewEnv(intake.NewMemory(), nil)
			require.NoError(t, approve(t, e, e.Record(t, intaketest.Signal("e1", "")), body))
		})
	}
}
