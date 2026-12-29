package queries

import (
	"slices"
)

// isValid has a rule for each type that a query uses. A new type needs its own rule.
func isValid(value any) bool {
	switch value := value.(type) {
	case nil:
		// NULL, see optional.
		return true
	case string:
		return value != ""
	case []byte:
		return len(value) > 0
	case int32:
		return value > 0
	case int64:
		return value > 0
	case *int64:
		return value == nil || *value > 0
	case []int64:
		return !slices.ContainsFunc(value, func(number int64) bool { return number < 1 })
	default:
		return false
	}
}

// optional makes NULL from nil. For any other parameter, nil is a wrong value.
func optional(content []byte) any {
	if content == nil {
		return nil
	}
	return content
}
