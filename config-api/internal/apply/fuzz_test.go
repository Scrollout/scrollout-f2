package apply

import (
	"slices"
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/settings"
)

func FuzzReadState(f *testing.F) {
	for _, seed := range []string{
		`{"refused":[],"removed":[]}`, `{"current":2,"refused":[{"revision":4,"reason":"unknownFormat"}],"removed":[3]}`,
		`{"current":-1}`, `{"refused":[{"revision":0,"reason":"x"}]}`, `{} x`, `null`, `{"refused":[{"revision":4,"reason":"newReason"}]}`,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		state, err := readState(strings.NewReader(text))
		if err != nil {
			return
		}
		for number, reason := range state.Refused {
			checkRefusal(t, text, number, reason)
		}
		if state.Current < 0 || slices.ContainsFunc(state.Removed, func(number settings.RevisionNumber) bool { return number < 1 }) {
			t.Errorf("%q gives %+v", text, state)
		}
	})
}

// checkRefusal needs the number of a revision, and a reason that is safe in a page and in a log.
func checkRefusal(t *testing.T, text string, number settings.RevisionNumber, reason string) {
	t.Helper()
	if number < 1 || reason == "" || len(reason) > 64 || strings.ContainsAny(reason, " \n\"<>") {
		t.Errorf("%q: the refusal %d %q is accepted", text, number, reason)
	}
}

// The answer is one JSON object. Text after it means that nobody can trust the first part.
func TestAStateWithTextAfterItIsRefused(t *testing.T) {
	t.Parallel()
	if state, err := readState(strings.NewReader(`{"current":2,"refused":[],"removed":[]} x`)); err == nil {
		t.Errorf("got %+v, want an error", state)
	}
}
