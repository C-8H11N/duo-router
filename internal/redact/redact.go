// Package redact removes common sensitive tokens from text with deterministic
// regular expressions. It runs before (and after) the model-based rewriter so
// secrets never depend on a small model's judgement.
package redact

import "regexp"

var (
	privateKey = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	jwt        = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{4,}\b`)
	skKey      = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{8,}\b`)
	awsKey     = regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)
	ghToken    = regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}\b`)
	slackToken = regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`)
	bearer     = regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._\-]{10,}`)
	secretKV   = regexp.MustCompile(`(?i)\b(api[_-]?key|apikey|access[_-]?key|secret[_-]?key|client[_-]?secret|app[_-]?secret|token)\b\s*[:=]\s*["']?[A-Za-z0-9._\-]{6,}["']?`)
	passwordKV = regexp.MustCompile(`(?i)\b(password|passwd|pwd)\b\s*[:=]\s*["']?[^\s"']{4,}["']?`)
	email      = regexp.MustCompile(`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`)
	ipv6       = regexp.MustCompile(`\b(?:[0-9a-fA-F]{1,4}:){2,7}[0-9a-fA-F]{1,4}\b`)
	ipv4       = regexp.MustCompile(`\b(?:(?:25[0-5]|2[0-4]\d|1?\d?\d)\.){3}(?:25[0-5]|2[0-4]\d|1?\d?\d)\b`)
	domain     = regexp.MustCompile(`\b((?:[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+)([a-zA-Z]{2,12})\b`)
	phoneCN    = regexp.MustCompile(`\b1[3-9]\d{9}\b`)
	idCard     = regexp.MustCompile(`\b\d{17}[\dXx]\b`)
)

// tlds are suffixes that are treated as hostnames. Code extensions (php, js,
// json, py, so, sh, ...) are deliberately absent so file names are untouched.
var tlds = map[string]bool{
	"com": true, "cn": true, "net": true, "org": true, "io": true, "edu": true,
	"gov": true, "mil": true, "int": true, "info": true, "biz": true, "xyz": true,
	"top": true, "me": true, "tv": true, "co": true, "ai": true, "app": true,
	"dev": true, "cloud": true, "tech": true, "site": true, "online": true,
	"shop": true, "store": true, "work": true, "vip": true, "ltd": true,
	"group": true, "ink": true, "run": true, "us": true, "uk": true, "de": true,
	"jp": true, "fr": true, "ru": true, "hk": true, "tw": true, "sg": true,
	"au": true, "ca": true, "in": true, "br": true, "nl": true, "se": true,
	"no": true, "fi": true, "it": true, "es": true, "ch": true, "at": true,
	"be": true, "dk": true, "cz": true, "pt": true, "gr": true, "il": true,
	"kr": true, "mx": true, "ar": true, "cl": true, "za": true, "tr": true,
	"ua": true, "vn": true, "th": true, "my": true, "id": true, "ph": true,
	"nz": true, "ie": true, "local": true, "internal": true, "lan": true,
	"corp": true, "home": true,
}

var intranetSuffix = map[string]bool{"local": true, "internal": true, "lan": true, "corp": true, "home": true}

// Redact replaces common sensitive identifiers and returns the new text plus a
// rough count of substitutions.
func Redact(s string) (string, int) {
	hits := 0

	s = privateKey.ReplaceAllStringFunc(s, func(string) string { hits++; return "<REDACTED_PRIVATE_KEY>" })
	s = jwt.ReplaceAllStringFunc(s, func(string) string { hits++; return "<REDACTED_JWT>" })
	s = skKey.ReplaceAllStringFunc(s, func(string) string { hits++; return "<REDACTED>" })
	s = awsKey.ReplaceAllStringFunc(s, func(string) string { hits++; return "<REDACTED>" })
	s = ghToken.ReplaceAllStringFunc(s, func(string) string { hits++; return "<REDACTED>" })
	s = slackToken.ReplaceAllStringFunc(s, func(string) string { hits++; return "<REDACTED>" })
	s = bearer.ReplaceAllStringFunc(s, func(string) string { hits++; return "Bearer <REDACTED>" })
	s = secretKV.ReplaceAllStringFunc(s, func(m string) string {
		if sub := regexp.MustCompile(`(?i)^([a-z_\-]+)`).FindStringSubmatch(m); sub != nil {
			hits++
			return sub[1] + "=<REDACTED>"
		}
		return m
	})
	s = passwordKV.ReplaceAllStringFunc(s, func(m string) string {
		if sub := regexp.MustCompile(`(?i)^([a-z]+)`).FindStringSubmatch(m); sub != nil {
			hits++
			return sub[1] + "=<REDACTED>"
		}
		return m
	})
	s = email.ReplaceAllStringFunc(s, func(m string) string {
		if m == "user@example.com" {
			return m
		}
		hits++
		return "user@example.com"
	})
	s = ipv6.ReplaceAllStringFunc(s, func(string) string { hits++; return "2001:db8::1" })
	s = ipv4.ReplaceAllStringFunc(s, func(m string) string {
		if m == "10.0.0.1" || m == "203.0.113.10" {
			return m
		}
		hits++
		return "10.0.0.1"
	})
	s = domain.ReplaceAllStringFunc(s, func(m string) string {
		sub := domain.FindStringSubmatch(m)
		if sub == nil {
			return m
		}
		suffix := stringsLower(sub[2])
		if !tlds[suffix] {
			return m
		}
		target := "example.com"
		if intranetSuffix[suffix] {
			target = "intranet.local"
		}
		if m == target {
			return m
		}
		hits++
		return target
	})
	s = phoneCN.ReplaceAllStringFunc(s, func(m string) string {
		if m == "13800000000" {
			return m
		}
		hits++
		return "13800000000"
	})
	s = idCard.ReplaceAllStringFunc(s, func(m string) string {
		if m == "110101199001011234" {
			return m
		}
		hits++
		return "110101199001011234"
	})
	return s, hits
}

func stringsLower(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}
