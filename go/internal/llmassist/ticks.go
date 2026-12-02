package llmassist

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TickCode wraps tokens whose shape is already code: a path, an address, a
// filename, snake_case, a latin hyphen chain, or a word that mixes letters
// with digits. A bare word in another alphabet is left alone.
func TickCode(src string) (string, int) {
	lines := strings.Split(src, "\n")
	fenced := false
	n := 0
	for i, line := range lines {
		if fenceLine.MatchString(line) {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		next, k := tickLine(line)
		lines[i] = next
		n += k
	}
	return strings.Join(lines, "\n"), n
}

var (
	fenceLine  = regexp.MustCompile(`^[ \t]{0,3}(` + "`{3,}|~{3,})")
	inlineCode = regexp.MustCompile("`[^`\n]*`")
	inlineBold = regexp.MustCompile(`\*\*[^*]*\*\*`)
	codeToken  = regexp.MustCompile(`(?:/|[A-Za-z0-9_])(?:[A-Za-z0-9_./:+-]*[A-Za-z0-9_])?`)
	snakeToken = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*_[A-Za-z0-9]*[A-Za-z0-9]$`)
	kebabToken = regexp.MustCompile(`^[A-Za-z0-9]{2,}(?:-[A-Za-z0-9]{2,})+$`)
)

var codeExts = map[string]bool{
	"c": true, "cfg": true, "conf": true, "cpp": true, "css": true, "csv": true,
	"go": true, "h": true, "html": true, "ini": true, "js": true, "json": true,
	"jsx": true, "log": true, "lua": true, "md": true, "php": true, "py": true,
	"rb": true, "rs": true, "service": true, "sh": true, "sql": true, "svelte": true,
	"toml": true, "ts": true, "tsx": true, "txt": true, "xml": true, "yaml": true,
	"yml": true, "zig": true,
}

func tickLine(line string) (string, int) {
	protected := append(inlineCode.FindAllStringIndex(line, -1), inlineBold.FindAllStringIndex(line, -1)...)
	var hits [][2]int
	for _, span := range codeToken.FindAllStringIndex(line, -1) {
		if overlaps(span, protected) || !codeShape(line[span[0]:span[1]]) {
			continue
		}
		hits = append(hits, [2]int{span[0], span[1]})
	}
	for i := len(hits) - 1; i >= 0; i-- {
		a, b := hits[i][0], hits[i][1]
		line = line[:a] + "`" + line[a:b] + "`" + line[b:]
	}
	return line, len(hits)
}

func overlaps(span []int, protected [][]int) bool {
	for _, p := range protected {
		if span[0] < p[1] && p[0] < span[1] {
			return true
		}
	}
	return false
}

func codeShape(tok string) bool {
	if utf8.RuneCountInString(tok) < 3 || isIPv4(tok) {
		return utf8.RuneCountInString(tok) >= 3 && isIPv4(tok)
	}
	if strings.Contains(tok, "/") && (hasLetter(tok) || strings.Count(tok, "/") >= 2) {
		return true
	}
	if hasCodeExt(tok) || snakeToken.MatchString(tok) {
		return true
	}
	if kebabToken.MatchString(tok) && hasLetter(tok) {
		return true
	}
	return mixedAlphaNum(tok)
}

func isIPv4(tok string) bool {
	host := tok
	if i := strings.LastIndex(tok, ":"); i > 0 {
		port := tok[i+1:]
		if port == "" || len(port) > 5 || strings.Trim(port, "0123456789") != "" {
			return false
		}
		if _, err := strconv.Atoi(port); err != nil {
			return false
		}
		host = tok[:i]
	}
	parts := strings.Split(host, ".")
	if len(parts) != 4 {
		return false
	}
	for _, p := range parts {
		if p == "" || len(p) > 3 || strings.Trim(p, "0123456789") != "" {
			return false
		}
		n, err := strconv.Atoi(p)
		if err != nil || n > 255 {
			return false
		}
	}
	return true
}

func hasLetter(tok string) bool {
	for _, r := range tok {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func hasCodeExt(tok string) bool {
	base := tok
	if i := strings.LastIndex(tok, "/"); i >= 0 {
		base = tok[i+1:]
	}
	i := strings.LastIndex(base, ".")
	if i <= 0 || i == len(base)-1 {
		return false
	}
	return codeExts[strings.ToLower(base[i+1:])]
}

func mixedAlphaNum(tok string) bool {
	if strings.ContainsAny(tok, "/_-") {
		return false
	}
	letters, digits := false, false
	for _, r := range tok {
		switch {
		case r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z':
			letters = true
		case r >= '0' && r <= '9':
			digits = true
		case r == '.' || r == ':':
		default:
			return false
		}
	}
	return letters && digits
}
