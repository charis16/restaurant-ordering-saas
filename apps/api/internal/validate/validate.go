// Package validate holds small input validators shared by merchant modules.
// It only checks request shape; business rules live in the service layer.
package validate

import "regexp"

var (
	slugPattern  = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
)

// Slug reports whether a value matches the tenant/outlet slug format and does
// not exceed a reasonable length (see DATABASE.md).
func Slug(value string) bool {
	return len(value) <= 63 && slugPattern.MatchString(value)
}

// Email reports whether a value looks like an email address. It mirrors the
// database check constraint to fail fast with a field-level error.
func Email(value string) bool {
	return len(value) <= 254 && emailPattern.MatchString(value)
}

// NotBlank reports whether a value contains at least one non-space character.
func NotBlank(value string) bool {
	for _, r := range value {
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' {
			return true
		}
	}
	return false
}
