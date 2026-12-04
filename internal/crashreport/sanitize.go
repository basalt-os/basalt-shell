package crashreport

import (
	"regexp"
	"strings"
)

// Sanitizer removes what names the person or the computer from report
// text. Every line of a report goes through Clean, the trace included.
type Sanitizer struct {
	User string // the person's account name
	Home string // their home directory
	Host string // the computer's host name
}

var (
	reEmail = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	reURL   = regexp.MustCompile(`\b[a-z][a-z0-9+.-]*://[^\s"'<>)\]]+`)
	// Secrets by their shape: tokens of well-known services, JSON web
	// tokens, a Bearer header, and key=value pairs whose key says secret.
	reTokens = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|sk-[A-Za-z0-9_-]{16,}|xox[abprs]-[A-Za-z0-9-]{10,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{30,}|glpat-[A-Za-z0-9_-]{16,}|eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,})`)
	reBearer = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`)
	reKeyVal = regexp.MustCompile(`(?i)\b([A-Za-z0-9_.-]*(?:pass(?:word|wd)?|secret|token|api[_-]?key|auth|cookie|session[_-]?id|private[_-]?key)[A-Za-z0-9_.-]*)(\s*[=:]\s*)("[^"]*"|'[^']*'|\S+)`)
	// Long hexadecimal or base64 strings: keys, machine and boot ids.
	reLongHex = regexp.MustCompile(`\b[0-9a-fA-F]{32,}\b`)
	reLongB64 = regexp.MustCompile(`\b[A-Za-z0-9+/_-]{40,}={0,2}`)
	reIPv4    = regexp.MustCompile(`\b(?:(?:25[0-5]|2[0-4]\d|1?\d?\d)\.){3}(?:25[0-5]|2[0-4]\d|1?\d?\d)\b`)
	reIPv6    = regexp.MustCompile(`(?i)\b(?:[0-9a-f]{1,4}:){2,7}(?::|[0-9a-f]{1,4})\b|(?i)\b(?:[0-9a-f]{1,4}:){1,6}:(?:[0-9a-f]{1,4}:?)*\b`)
	reMAC     = regexp.MustCompile(`(?i)\b(?:[0-9a-f]{2}[:-]){5}[0-9a-f]{2}\b`)
	// Paths that hold the person's files: anything under a home, the
	// temporary and removable media directories.
	rePersonalPath = regexp.MustCompile(`(?:/var)?/home/[^\s/"'<>:]+(?:/[^\s"'<>:,;)\]]*)?|/(?:tmp|media|mnt|run/media)/[^\s"'<>:,;)\]]+`)
	reTildePath    = regexp.MustCompile(`~/[^\s"'<>:,;)\]]+`)
	reRunUser      = regexp.MustCompile(`/run/user/\d+`)
)

// Clean returns s without names of the person, the computer, files,
// addresses or secrets.
func (z Sanitizer) Clean(s string) string {
	s = reTokens.ReplaceAllString(s, "<secret>")
	s = reBearer.ReplaceAllString(s, "$1 <secret>")
	s = reKeyVal.ReplaceAllString(s, "$1$2<secret>")
	s = reEmail.ReplaceAllString(s, "<email>")
	s = reURL.ReplaceAllString(s, "<url>")
	s = rePersonalPath.ReplaceAllStringFunc(s, func(p string) string {
		if strings.HasPrefix(p, "/home/") || strings.HasPrefix(p, "/var/home/") {
			return "~/<path>"
		}
		return "<path>"
	})
	// A home outside /home.
	if z.Home != "" && z.Home != "/" {
		s = strings.ReplaceAll(s, strings.TrimRight(z.Home, "/"), "~")
	}
	s = reTildePath.ReplaceAllString(s, "~/<path>")
	s = reRunUser.ReplaceAllString(s, "/run/user/<uid>")
	s = reMAC.ReplaceAllString(s, "<mac>")
	s = reIPv4.ReplaceAllString(s, "<ip>")
	s = reIPv6.ReplaceAllStringFunc(s, func(m string) string {
		// Times (12:30:45), short version strings and C++ scopes
		// (Bad::x) are not addresses.
		if (strings.Count(m, ":") < 3 && !strings.Contains(m, "::")) || !strings.ContainsAny(m, "0123456789") {
			return m
		}
		return "<ip>"
	})
	s = reLongHex.ReplaceAllString(s, "<hex>")
	s = reLongB64.ReplaceAllStringFunc(s, func(m string) string {
		// A long word of letters only is a mangled C++ name, not a key.
		if strings.ContainsAny(m, "0123456789") && strings.ContainsAny(m, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") &&
			strings.ContainsAny(m, "abcdefghijklmnopqrstuvwxyz") && !strings.HasPrefix(m, "_Z") {
			return "<secret>"
		}
		return m
	})
	s = replaceWord(s, z.Host, "<host>")
	s = replaceWord(s, z.User, "<user>")
	return s
}

// genericNames are host and account names every installation shares
// (the installer's default host name is the distribution's): replacing
// them would hide words of the report and protect nothing.
var genericNames = map[string]bool{"localhost": true, "localhost.localdomain": true, "basalt": true, "fedora": true, "root": true}

// replaceWord replaces name where it stands as a word (a host or user
// name inside another word, like "ed" in "used" or "basalt" in
// "basalt-shell", stays).
func replaceWord(s, name, with string) string {
	if len(name) < 2 || genericNames[strings.ToLower(name)] {
		return s
	}
	re := regexp.MustCompile(`(^|[^A-Za-z0-9_-])` + regexp.QuoteMeta(name) + `($|[^A-Za-z0-9_-])`)
	for {
		n := re.ReplaceAllString(s, "${1}"+with+"${2}")
		if n == s {
			return n
		}
		s = n
	}
}
