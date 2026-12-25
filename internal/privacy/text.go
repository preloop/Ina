// Package privacy screens text before display or publication.
package privacy

import "regexp"

var sensitive = regexp.MustCompile(`(?i)(www\.|https?:|@|gh[pousr]_|github_pat_|glpat-|[rs]k_(live|test)_|\bsk-[a-z0-9_-]{8}|` +
	`xox[baprs]-|AKIA[A-Z0-9]{16}|AIza[\w-]{20}|eyJ[\w-]{8}\.|[a-z0-9]{32}|private key|` +
	`\bbearer +[a-z0-9._-]{4}|(token|password|passwd|secret|api[ _-]?key|authorization) *[:=])`)

// Sensitive flags common credential formats and links. Review is still needed.
func Sensitive(s string) bool { return sensitive.MatchString(s) }
