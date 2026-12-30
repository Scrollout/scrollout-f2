package queries

import (
	"bytes"
)

// isValid has a rule for each type that a query uses. A new type needs its own rule.
func isValid(value any) bool {
	switch value := value.(type) {
	case string:
		return value != ""
	case []byte:
		// Only the zero value of a hash has no other byte than 0.
		return len(bytes.Trim(value, "\x00")) > 0
	case int64:
		// The key of a lock is a part of a hash, so each number is correct.
		return true
	default:
		return false
	}
}
