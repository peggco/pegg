package memory

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type SearchHit struct {
	ID    string
	Type  string
	Date  string
	File  string
	Title string
	Text  string
	Score int
}

func sanitize(s string) string {
	s = strings.ReplaceAll(s, "|", "-")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return strings.TrimSpace(s)
}

func splitBlocks(content string) []string {
	var blocks []string
	start := -1
	i := 0
	for i <= len(content) {
		lineEnd := strings.IndexByte(content[i:], '\n')
		var line string
		var next int
		if lineEnd < 0 {
			line = content[i:]
			next = len(content) + 1
		} else {
			line = content[i : i+lineEnd]
			next = i + lineEnd + 1
		}
		if strings.HasPrefix(line, "## ") {
			if start >= 0 {
				if b := strings.TrimSpace(content[start:i]); b != "" {
					blocks = append(blocks, b)
				}
			}
			start = i
		}
		if lineEnd < 0 {
			break
		}
		i = next
	}
	if start >= 0 {
		if b := strings.TrimSpace(content[start:]); b != "" {
			blocks = append(blocks, b)
		}
	}
	return blocks
}

func extractBlock(content, heading string) (string, bool) {
	blocks := splitBlocks(content)
	for _, b := range blocks {
		if strings.HasPrefix(b, heading) {
			return b, true
		}
	}
	return "", false
}

func extractID(block string) string {
	if !strings.HasPrefix(block, "## ") {
		return ""
	}
	rest := block[3:]
	offset := 0
	switch {
	case strings.HasPrefix(rest, "obs-"):
		offset = len("obs-")
	case strings.HasPrefix(rest, "sum-"):
		offset = len("sum-")
	default:
		return ""
	}
	hexStart := 3 + offset
	n := 0
	for hexStart+n < len(block) {
		c := block[hexStart+n]
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') {
			n++
			continue
		}
		break
	}
	if n < 6 {
		return ""
	}
	return block[3 : hexStart+n]
}

func parseBlockHeader(block string) (id, typ, title, date string) {
	header := firstHeading(block)
	if header == "" {
		return extractID(block), "", "", ""
	}
	id = extractID(block)
	rest := strings.TrimPrefix(header, "## ")
	if i := strings.Index(rest, "["); i >= 0 {
		if j := strings.Index(rest[i:], "]"); j > 1 {
			typ = strings.TrimSpace(rest[i+1 : i+j])
			rest = strings.TrimSpace(rest[i+j+1:])
		}
	}
	if i := strings.Index(rest, "—"); i >= 0 {
		title = strings.TrimSpace(rest[:i])
		date = strings.TrimSpace(rest[i+len("—"):])
	} else {
		title = rest
	}
	return id, typ, title, date
}

func xmlEscape(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return r.Replace(s)
}

func parseGateIndices(out string) []int {
	out = stripFences(strings.TrimSpace(out))
	if out == "" || strings.Contains(strings.ToLower(out), "none") {
		return nil
	}
	var idx []int
	for _, part := range strings.FieldsFunc(out, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	}) {
		part = strings.TrimSpace(strings.TrimRight(part, ".,;:"))
		n, err := strconv.Atoi(part)
		if err != nil {
			continue
		}
		idx = append(idx, n-1)
	}
	return idx
}

func firstHeading(block string) string {
	if strings.HasPrefix(block, "## ") {
		if i := strings.IndexByte(block, '\n'); i >= 0 {
			return block[3:i]
		}
		return block[3:]
	}
	start := 0
	for start < len(block) {
		idx := strings.IndexByte(block[start:], '\n')
		var line string
		if idx < 0 {
			line = block[start:]
		} else {
			line = block[start : start+idx]
		}
		if strings.HasPrefix(line, "## ") {
			return line[3:]
		}
		if idx < 0 {
			break
		}
		start += idx + 1
	}
	return ""
}

func scoreBlock(lowerQuery string, terms []string, title, body string) int {
	if lowerQuery == "" {
		return 0
	}
	if !isASCIIText(lowerQuery) {
		lowerTitle := strings.ToLower(title)
		lowerBody := strings.ToLower(body)
		if strings.Contains(lowerTitle, lowerQuery) {
			return 100 + len(terms)
		}
		score := 0
		for _, t := range terms {
			if t == "" {
				continue
			}
			if strings.Contains(lowerTitle, t) {
				score += 4
			}
			if strings.Contains(lowerBody, t) {
				score += 1
			}
		}
		return score
	}
	if containsFoldASCII(title, lowerQuery) {
		return 100 + len(terms)
	}
	score := 0
	for _, t := range terms {
		if t == "" {
			continue
		}
		if containsFoldASCII(title, t) {
			score += 4
		}
		if containsFoldASCII(body, t) {
			score += 1
		}
	}
	return score
}

func isASCIIText(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func containsFoldASCII(haystack, lowerNeedle string) bool {
	if lowerNeedle == "" {
		return true
	}
	for i := 0; i < len(lowerNeedle); i++ {
		if lowerNeedle[i] >= 0x80 {
			return strings.Contains(strings.ToLower(haystack), lowerNeedle)
		}
	}
	first := lowerNeedle[0]
	for i := 0; i < len(haystack); {
		c := haystack[i]
		if c >= 0x80 {
			r, size := utf8.DecodeRuneInString(haystack[i:])
			lr := unicode.ToLower(r)
			if lr < 0x80 && byte(lr) == first && matchFoldASCIITail(haystack[i+size:], lowerNeedle[1:]) {
				return true
			}
			i += size
			continue
		}
		if asciiLower(c) != first {
			i++
			continue
		}
		if matchFoldASCIITail(haystack[i+1:], lowerNeedle[1:]) {
			return true
		}
		i++
	}
	return false
}

func matchFoldASCIITail(haystack, needled string) bool {
	for k := 0; k < len(needled); k++ {
		if len(haystack) == 0 {
			return false
		}
		c := haystack[0]
		if c < 0x80 {
			if asciiLower(c) != needled[k] {
				return false
			}
			haystack = haystack[1:]
			continue
		}
		r, size := utf8.DecodeRuneInString(haystack)
		lr := unicode.ToLower(r)
		if lr >= 0x80 || byte(lr) != needled[k] {
			return false
		}
		haystack = haystack[size:]
	}
	return true
}

func asciiLower(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

func clampTo(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
