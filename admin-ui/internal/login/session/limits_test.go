package session

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestTheExactEndOfAToken(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		for _, rest := range []time.Duration{renewBefore - 1, renewBefore, renewBefore + 1} {
			expect.Equal(t, "valid with a rest of "+rest.String(), isValid(Tokens{Expires: time.Now().Add(rest)}), rest > renewBefore)
		}
		expect.Equal(t, "valid without a known end", isValid(Tokens{}), true)
	})
}

func TestATokenIsOldAfterOneMinute(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		for _, test := range []struct {
			age   time.Duration
			isOld bool
		}{{60*time.Second - 1, false}, {60 * time.Second, true}} {
			tokens := Tokens{Refresh: "refresh", Expires: time.Now().Add(time.Hour), Received: time.Now().Add(-test.age)}
			expect.Equal(t, "a use renews a token of "+test.age.String(), needsRenewal(tokens, Use), test.isOld)
			expect.Equal(t, "a question renews a token of "+test.age.String(), needsRenewal(tokens, Watch), false)
		}
	})
}

// A use moves only the end without activity. If both ends come at the same time, it changes nothing.
func TestAPersonExtendsOnlyWhatAUseMoves(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		for name, test := range map[string]struct {
			withoutActivity, inTotal time.Duration
			tokens                   Tokens
			want                     TimeLeft
		}{
			"the hour ends first":         {time.Hour, time.Hour + 1, Tokens{}, TimeLeft{59 * time.Minute, true}},
			"both end at the same time":   {time.Hour, time.Hour, Tokens{}, TimeLeft{59 * time.Minute, false}},
			"the 24 hours end first":      {time.Hour, 5 * time.Minute, Tokens{}, TimeLeft{4 * time.Minute, false}},
			"the token ends first":        {time.Hour, 2 * time.Hour, Tokens{Expires: time.Now().Add(time.Minute)}, TimeLeft{50 * time.Second, false}},
			"something renews this token": {time.Hour, 2 * time.Hour, Tokens{Refresh: "a", Expires: time.Now().Add(time.Minute)}, TimeLeft{59 * time.Minute, true}},
			"the last seconds":            {30 * time.Second, time.Hour, Tokens{}, TimeLeft{0, true}},
		} {
			expect.Equal(t, name, timeLeft(test.withoutActivity, test.inTotal, test.tokens), test.want)
		}
	})
}
