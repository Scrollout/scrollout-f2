// Package levels has the reject limit of each spam level. The table belongs to the release and is not a setting.
package levels

// RejectLimit gives the score from which a message is refused. It reports false for a level that this release does not know.
func RejectLimit(level int) (float64, bool) {
	switch level {
	case 1:
		return 5.0, true
	case 5:
		return 7.0, true
	case 10:
		return 9.5, true
	default:
		return 0, false
	}
}
