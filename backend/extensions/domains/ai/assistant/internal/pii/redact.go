// Package pii scrubs personally identifiable information and credentials from
// document chunks and prompts before sending text to external LLM APIs.
package pii

import "regexp"

var redactors = []struct {
	re          *regexp.Regexp
	replacement string
}{
	{regexp.MustCompile(`-----BEGIN (?:RSA |EC |DSA |OPENSSH |PGP )?PRIVATE KEY-----[\s\S]*?-----END (?:RSA |EC |DSA |OPENSSH |PGP )?PRIVATE KEY-----`), "[REDACTED_PRIVATE_KEY]"},
	{regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`), "[REDACTED_CLOUD_KEY]"},
	{regexp.MustCompile(`\b(?:ghp_[A-Za-z0-9]{36}|github_pat_[A-Za-z0-9_]{22,82})\b`), "[REDACTED_GITHUB_TOKEN]"},
	{regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`), "[REDACTED_JWT]"},
	{regexp.MustCompile(`\b[1-9]\d{5}(19|20)\d{2}(0[1-9]|1[0-2])(0[1-9]|[12]\d|3[01])\d{3}[\dXx]\b`), "[REDACTED_ID_CARD]"},
	{regexp.MustCompile(`\b(?:4\d{12}(?:\d{3})?|5[1-5]\d{14}|62\d{14,17}|3[47]\d{13})\b`), "[REDACTED_CARD]"},
	{regexp.MustCompile(`\b1[3-9]\d{9}\b`), "[REDACTED_PHONE]"},
	{regexp.MustCompile(`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`), "[REDACTED_EMAIL]"},
}

func Redact(text string) string {
	out := text
	for _, r := range redactors {
		out = r.re.ReplaceAllString(out, r.replacement)
	}
	return out
}
