// Package levels has the reject limit of each spam level. The table belongs to the release and is not a setting.
package levels

import "github.com/Scrollout/scrollout-f2-shared/assert"

// Score is the sum of the weights that Rspamd gives to a message.
type Score float64

// Level is a spam level that this release knows. Only Parse makes one.
type Level struct{ limit Score }

// Parse finds the level with this number. It reports false for a number that this release does not know.
func Parse(number int) (Level, bool) {
	switch number {
	case 1:
		return Level{5.0}, true
	case 5:
		return Level{7.0}, true
	case 10:
		return Level{9.5}, true
	default:
		return Level{}, false
	}
}

// RejectLimit is the score from which a message is rejected.
func (l Level) RejectLimit() Score {
	assert.Require(assert.Parameter("level", l != Level{}, "use a level that Parse gives"))
	return l.limit
}
