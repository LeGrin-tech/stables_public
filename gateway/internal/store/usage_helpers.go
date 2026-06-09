package store

import "strings"

// nilIfEmpty returns nil when s is blank, otherwise returns s unchanged.
// Used for nullable text columns that should be NULL instead of empty string.
func nilIfEmpty(s string) interface{} {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

// emptyJSONIfEmpty returns "{}" when s is blank, otherwise returns s unchanged.
// Used for NOT NULL JSON columns that need a valid default.
func emptyJSONIfEmpty(s string) string {
	if strings.TrimSpace(s) == "" {
		return "{}"
	}
	return s
}

// emptyIfEmpty returns "" when s is blank, otherwise returns s unchanged.
// Used for NOT NULL text columns that need an empty string default instead of NULL.
func emptyIfEmpty(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return s
}
