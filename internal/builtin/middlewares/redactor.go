package middlewares

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/peggco/pegg/internal/llm"
)

const RedactionToken = "[**REDACTED**]"

var defaultSensitiveKeys = []string{
	"api_key", "apikey", "api-key", "x_api_key", "x-api-key",
	"secret", "secret_key", "secret-key", "secrets",
	"access_key", "access-key", "accesskey", "access_token", "access-token",
	"auth_token", "auth-token", "authorization",
	"authorization_header", "auth_header",
	"bearer", "auth", "credentials", "credential",
	"password", "passwd", "pwd", "token",
	"private_key", "private-key", "privatekey",
	"client_secret", "client-secret", "consumer_secret", "consumer-secret",
	"session_key", "session-key", "session_secret", "session-secret",
	"session_id", "session-id",
	"encryption_key", "encryption-key", "encrypt_key",
	"master_key", "master-key",
	"refresh_token", "refresh-token", "id_token", "id-token",
	"access_key_id", "access-key-id",
	"secret_access_key", "secret-access-key",
	"secret_key_id", "secret-key-id",
	"login_password", "login-password", "db_password", "db-password",
	"database_password", "database-password",
	"root_password", "root-password", "admin_password", "admin-password",
	"user_password", "user-password", "proxy_password", "proxy-password",
	"redis_password", "redis-password",
	"postgres_password", "postgres-password",
	"mysql_password", "mysql-password",
	"mongo_password", "mongo-password",
	"connection_string", "connection-string", "dsn",
	"database_url", "database-url", "db_url", "db-url",
	"mongodb_uri", "postgres_uri", "mysql_uri", "redis_uri",
	"jwt_secret", "jwt-secret", "hmac_secret", "hmac-secret",
	"signing_secret", "signing-secret", "webhook_secret", "webhook-secret",
	"cookie", "set_cookie", "csrf_token", "csrf-token",
	"xsrf_token", "xsrf-token",
	"slack_token", "slack-token", "bot_token", "bot-token",
	"github_token", "github-token", "gitlab_token", "gitlab-token",
	"npm_token", "npm-token", "pypi_token", "pypi-token",
	"sendgrid_api_key", "sendgrid-api-key",
	"twilio_auth_token", "twilio-auth-token",
	"stripe_secret_key", "stripe-secret-key",
	"s3_secret", "s3-secret", "s3_secret_key", "s3-secret-key",
	"aws_secret_access_key", "aws-secret-access-key",
	"aws_access_key_id", "aws-access-key-id",
	"firebase_api_key",
	"google_api_key", "google_application_credentials",
	"azure_storage_connection_string", "azure_connection_string",
	"openai_api_key", "anthropic_api_key", "gemini_api_key",
	"_auth_token", "_auth", "_password",
}

var (
	privateKeyRe = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----.*?-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`)
	jwtRe        = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`)
	bearerRe     = regexp.MustCompile(`(?i)(\bbearer\s+)([A-Za-z0-9._~+/=-]{10,})`)
	urlCredsRe   = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)[^/\s:@]+:[^/\s:@]+@`)
	netrcGateRe  = regexp.MustCompile(`(?im)^\s*(machine\s+\S+|default)\b`)
	netrcPassRe  = regexp.MustCompile(`(?i)(\bpassword\s+)(\S+)`)
)

type knownTokenCheck struct {
	re       *regexp.Regexp
	markers  []string
	telegram bool
}

var knownTokenChecks = []knownTokenCheck{
	{re: regexp.MustCompile(`\bsk-proj-[A-Za-z0-9_-]{20,}`), markers: []string{"sk-proj-"}},
	{re: regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}`), markers: []string{"sk-ant-"}},
	{re: regexp.MustCompile(`\bsk-or-[A-Za-z0-9_-]{20,}`), markers: []string{"sk-or-"}},
	{re: regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}`), markers: []string{"sk-"}},
	{re: regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`), markers: []string{"AKIA"}},
	{re: regexp.MustCompile(`\bASIA[0-9A-Z]{16}\b`), markers: []string{"ASIA"}},
	{re: regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`), markers: []string{"AIza"}},
	{re: regexp.MustCompile(`\bgh[pous]_[A-Za-z0-9]{36,}\b`), markers: []string{"ghp_", "gho_", "ghu_", "ghs_"}},
	{re: regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}\b`), markers: []string{"github_pat_"}},
	{re: regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}\b`), markers: []string{"glpat-"}},
	{re: regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`), markers: []string{"xox"}},
	{re: regexp.MustCompile(`\bsk_live_[0-9a-zA-Z]{24,}\b`), markers: []string{"sk_live_"}},
	{re: regexp.MustCompile(`\bsk_test_[0-9a-zA-Z]{24,}\b`), markers: []string{"sk_test_"}},
	{re: regexp.MustCompile(`\brk_live_[0-9a-zA-Z]{24,}\b`), markers: []string{"rk_live_"}},
	{re: regexp.MustCompile(`\brk_test_[0-9a-zA-Z]{24,}\b`), markers: []string{"rk_test_"}},
	{re: regexp.MustCompile(`\b\d{8,10}:[A-Za-z0-9_-]{35}\b`), telegram: true},
	{re: regexp.MustCompile(`\bSG\.[A-Za-z0-9_-]{20,}\b`), markers: []string{"SG."}},
	{re: regexp.MustCompile(`\bkey-[A-Za-z0-9_-]{20,}`), markers: []string{"key-"}},
	{re: regexp.MustCompile(`\bpypi-AgEIcHlwaS5vcmc[0-9A-Za-z_-]{40,}`), markers: []string{"pypi-"}},
	{re: regexp.MustCompile(`\bwhsec_[A-Za-z0-9]{20,}\b`), markers: []string{"whsec_"}},
}

var defaultKeySentinels = []string{
	"key", "secret", "token", "pass", "pwd", "auth", "credential",
	"connection", "dsn", "url", "uri", "cookie", "csrf", "xsrf",
	"bearer", "session",
}

type markerEntry struct {
	text string
	bit  uint64
}

type markerMatcher struct {
	byFirst [256][]markerEntry
}

func newMarkerMatcher(entries []markerEntry) *markerMatcher {
	m := &markerMatcher{}
	for _, e := range entries {
		if e.text == "" {
			continue
		}
		c := e.text[0]
		m.byFirst[c] = append(m.byFirst[c], e)
	}
	return m
}

func (m *markerMatcher) any(s string) bool {
	if m == nil {
		return false
	}
	for i := 0; i < len(s); i++ {
		entries := m.byFirst[s[i]]
		for _, e := range entries {
			if len(s)-i >= len(e.text) && s[i:i+len(e.text)] == e.text {
				return true
			}
		}
	}
	return false
}

func (m *markerMatcher) mask(s string) uint64 {
	if m == nil {
		return 0
	}
	var mask uint64
	for i := 0; i < len(s); i++ {
		entries := m.byFirst[s[i]]
		for _, e := range entries {
			if len(s)-i >= len(e.text) && s[i:i+len(e.text)] == e.text {
				mask |= e.bit
			}
		}
	}
	return mask
}

type keyValueFast struct {
	byFirst [256][]string
}

func buildKeyValueFast(keys map[string]struct{}) *keyValueFast {
	f := &keyValueFast{}
	seen := make(map[string]struct{}, len(keys))
	for key := range keys {
		lower := strings.ToLower(strings.TrimSpace(key))
		if !validFastKey(lower) {
			return nil
		}
		if _, ok := seen[lower]; ok {
			continue
		}
		seen[lower] = struct{}{}
		f.byFirst[lower[0]] = append(f.byFirst[lower[0]], lower)
	}
	for i := range f.byFirst {
		bucket := f.byFirst[i]
		sort.Slice(bucket, func(a, b int) bool {
			if len(bucket[a]) != len(bucket[b]) {
				return len(bucket[a]) > len(bucket[b])
			}
			return bucket[a] < bucket[b]
		})
	}
	return f
}

func validFastKey(k string) bool {
	if k == "" {
		return false
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return isRegexWordByte(k[0]) && isRegexWordByte(k[len(k)-1])
}

func isRegexSpaceByte(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\f', '\r':
		return true
	}
	return false
}

func (f *keyValueFast) redact(s, lower string) (string, bool) {
	if len(s) != len(lower) {
		return "", false
	}
	for i := 0; i < len(lower); i++ {
		if lower[i] >= 0x80 {
			return "", false
		}
	}
	var b strings.Builder
	last := 0
	found := false
	for i := 0; i < len(lower); {
		entries := f.byFirst[lower[i]]
		if len(entries) == 0 {
			i++
			continue
		}
		if i > 0 && isRegexWordByte(lower[i-1]) {
			i++
			continue
		}
		matched := false
		for _, key := range entries {
			if len(lower)-i < len(key) || lower[i:i+len(key)] != key {
				continue
			}
			endKey := i + len(key)
			if endKey < len(lower) && isRegexWordByte(lower[endKey]) {
				continue
			}
			j := endKey
			if j < len(lower) && (lower[j] == '"' || lower[j] == '\'') {
				j++
			}
			for j < len(lower) && isRegexSpaceByte(lower[j]) {
				j++
			}
			if j >= len(lower) || (lower[j] != ':' && lower[j] != '=') {
				continue
			}
			j++
			for j < len(lower) && isRegexSpaceByte(lower[j]) {
				j++
			}
			valStart := j
			valEnd := -1
			var quote byte
			if j < len(lower) && lower[j] == '"' {
				k := j + 1
				for k < len(lower) {
					if lower[k] == '\\' {
						if k+1 >= len(lower) || lower[k+1] == '\n' {
							break
						}
						k += 2
						continue
					}
					if lower[k] == '"' {
						valEnd = k + 1
						quote = '"'
						break
					}
					k++
				}
			}
			if valEnd < 0 && j < len(lower) && lower[j] == '\'' {
				if idx := strings.IndexByte(lower[j+1:], '\''); idx >= 0 {
					valEnd = j + 1 + idx + 1
					quote = '\''
				}
			}
			if valEnd < 0 {
				k := j
				for k < len(lower) {
					c := lower[k]
					if c == '\n' || c == ',' || c == ';' || c == '}' || c == ']' {
						break
					}
					k++
				}
				if k == j {
					continue
				}
				valEnd = k
			}
			if !found {
				found = true
				b.Grow(len(s))
			}
			b.WriteString(s[last:i])
			b.WriteString(s[i:valStart])
			switch quote {
			case '"':
				b.WriteString(`"[**REDACTED**]"`)
			case '\'':
				b.WriteString(`'[**REDACTED**]'`)
			default:
				b.WriteString(RedactionToken)
			}
			last = valEnd
			i = valEnd
			matched = true
			break
		}
		if !matched {
			i++
		}
	}
	if !found {
		return s, true
	}
	b.WriteString(s[last:])
	return b.String(), true
}

func buildKnownTokenMatcher() *markerMatcher {
	var entries []markerEntry
	for i := range knownTokenChecks {
		for _, marker := range knownTokenChecks[i].markers {
			entries = append(entries, markerEntry{text: marker, bit: 1 << uint(i)})
		}
	}
	return newMarkerMatcher(entries)
}

func buildKeyMatcher(sentinels []string) *markerMatcher {
	entries := make([]markerEntry, 0, len(sentinels))
	for _, s := range sentinels {
		entries = append(entries, markerEntry{text: s, bit: 1})
	}
	return newMarkerMatcher(entries)
}

var knownTokenMatcher = buildKnownTokenMatcher()

type redactor struct {
	sensitiveKeys         map[string]struct{}
	keySentinels          []string
	keyMatcher            *markerMatcher
	keyFast               *keyValueFast
	keyValueRe            *regexp.Regexp
	keyValueEnabled       bool
	knownTokensEnabled    bool
	privateKeysEnabled    bool
	urlsEnabled           bool
	netrcEnabled          bool
	highEntropyEnabled    bool
	highEntropyMinLength  int
	highEntropyMinEntropy float64
}

type RedactionOption func(*redactor)

func WithSensitiveKeys(keys ...string) RedactionOption {
	return func(r *redactor) {
		for _, k := range keys {
			if k != "" {
				r.sensitiveKeys[k] = struct{}{}
			}
		}
	}
}

func WithDisableKeyValue() RedactionOption { return func(r *redactor) { r.keyValueEnabled = false } }
func WithDisableKnownTokens() RedactionOption {
	return func(r *redactor) { r.knownTokensEnabled = false }
}
func WithDisablePrivateKeys() RedactionOption {
	return func(r *redactor) { r.privateKeysEnabled = false }
}
func WithDisableURLs() RedactionOption  { return func(r *redactor) { r.urlsEnabled = false } }
func WithDisableNetrc() RedactionOption { return func(r *redactor) { r.netrcEnabled = false } }
func WithDisableHighEntropy() RedactionOption {
	return func(r *redactor) { r.highEntropyEnabled = false }
}

func WithHighEntropyMinLength(n int) RedactionOption {
	return func(r *redactor) {
		if n > 0 {
			if n < 8 {
				n = 8
			}
			r.highEntropyMinLength = n
		}
	}
}

func WithHighEntropyMinEntropy(f float64) RedactionOption {
	return func(r *redactor) {
		if f >= 0 {
			r.highEntropyMinEntropy = f
		}
	}
}

func newRedactor(opts ...RedactionOption) *redactor {
	r := &redactor{
		sensitiveKeys:         make(map[string]struct{}),
		keyValueEnabled:       true,
		knownTokensEnabled:    true,
		privateKeysEnabled:    true,
		urlsEnabled:           true,
		netrcEnabled:          true,
		highEntropyEnabled:    true,
		highEntropyMinLength:  24,
		highEntropyMinEntropy: 4.2,
	}
	for _, k := range defaultSensitiveKeys {
		r.sensitiveKeys[k] = struct{}{}
	}
	for _, opt := range opts {
		opt(r)
	}
	r.keySentinels = buildKeySentinels(r.sensitiveKeys)
	r.keyMatcher = buildKeyMatcher(r.keySentinels)
	r.keyFast = buildKeyValueFast(r.sensitiveKeys)
	r.keyValueRe = r.buildKeyValueRe()
	return r
}

func buildKeySentinels(keys map[string]struct{}) []string {
	sentinels := append([]string(nil), defaultKeySentinels...)
	for key := range keys {
		lower := strings.ToLower(strings.TrimSpace(key))
		if lower == "" {
			continue
		}
		folded := lower
		if !isASCIIString(lower) {
			folded, _ = foldForMatch(lower)
		}
		for _, candidate := range []string{lower, folded} {
			if candidate == "" {
				continue
			}
			covered := false
			for _, s := range sentinels {
				if strings.Contains(candidate, s) {
					covered = true
					break
				}
			}
			if !covered {
				sentinels = append(sentinels, candidate)
			}
		}
	}
	return sentinels
}

func (r *redactor) buildKeyValueRe() *regexp.Regexp {
	keys := make([]string, 0, len(r.sensitiveKeys))
	seen := make(map[string]struct{}, len(r.sensitiveKeys))
	for k := range r.sensitiveKeys {
		trimmed := strings.TrimSpace(k)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		keys = append(keys, regexp.QuoteMeta(trimmed))
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	return regexp.MustCompile(`(?i)(\b(?:` + strings.Join(keys, "|") + `)\b["']?\s*[:=]\s*)(?:"((?:[^"\\]|\\.)*)"|'([^']*)'|([^\n,;}\]]+))`)
}

var asciiFoldMap = buildASCIIFoldMap()

func buildASCIIFoldMap() map[rune]rune {
	m := make(map[rune]rune)
	for c := 'a'; c <= 'z'; c++ {
		m[c] = c
		for f := unicode.SimpleFold(c); f != c; f = unicode.SimpleFold(f) {
			m[f] = c
		}
	}
	return m
}

func foldForMatch(s string) (string, []int) {
	var b strings.Builder
	b.Grow(len(s))
	offsets := make([]int, 0, len(s)+1)
	for i, r := range s {
		fr := r
		if c, ok := asciiFoldMap[r]; ok {
			fr = c
		}
		if fr < utf8.RuneSelf {
			b.WriteByte(byte(fr))
			offsets = append(offsets, i)
			continue
		}
		start := b.Len()
		b.WriteRune(fr)
		for j := start; j < b.Len(); j++ {
			offsets = append(offsets, i)
		}
	}
	offsets = append(offsets, len(s))
	return b.String(), offsets
}

func (r *redactor) redactKeyValues(s string) string {
	folded := s
	var offsets []int
	if !isASCIIString(s) {
		folded, offsets = foldForMatch(s)
	}
	idxs := r.keyValueRe.FindAllStringSubmatchIndex(folded, -1)
	if len(idxs) == 0 {
		return s
	}
	mapPos := func(i int) int {
		if offsets == nil || i < 0 {
			return i
		}
		return offsets[i]
	}
	var b strings.Builder
	last := 0
	for _, m := range idxs {
		start := mapPos(m[0])
		end := mapPos(m[1])
		keyStart := mapPos(m[2])
		keyEnd := mapPos(m[3])
		b.WriteString(s[last:start])
		b.WriteString(s[keyStart:keyEnd])
		switch {
		case m[4] >= 0:
			b.WriteString(`"[**REDACTED**]"`)
		case m[6] >= 0:
			b.WriteString(`'[**REDACTED**]'`)
		default:
			b.WriteString(RedactionToken)
		}
		last = end
	}
	b.WriteString(s[last:])
	return b.String()
}

func (r *redactor) Redact(s string) string {
	if s == "" {
		return s
	}
	lower := strings.ToLower(s)
	if r.privateKeysEnabled && strings.Contains(s, "-----BEGIN ") {
		if next := privateKeyRe.ReplaceAllString(s, RedactionToken); next != s {
			s = next
			lower = strings.ToLower(s)
		}
	}
	if r.keyValueEnabled && (strings.Contains(s, ":") || strings.Contains(s, "=")) && (r.keyMatcher.any(lower) || !isASCIIString(s)) {
		var next string
		var fastOK bool
		if r.keyFast != nil && isASCIIString(s) {
			next, fastOK = r.keyFast.redact(s, lower)
		}
		if !fastOK {
			next = r.redactKeyValues(s)
		}
		if next != s {
			s = next
			lower = strings.ToLower(s)
		}
	}
	if r.urlsEnabled && strings.Contains(s, "://") && strings.Contains(s, "@") {
		if next := urlCredsRe.ReplaceAllString(s, `${1}[**REDACTED**]@`); next != s {
			s = next
			lower = strings.ToLower(s)
		}
	}
	if r.netrcEnabled && (strings.Contains(lower, "machine") || strings.Contains(lower, "default")) && netrcGateRe.MatchString(s) {
		if next := netrcPassRe.ReplaceAllString(s, `${1}[**REDACTED**]`); next != s {
			s = next
			lower = strings.ToLower(s)
		}
	}
	if r.knownTokensEnabled {
		mask := knownTokenMatcher.mask(s)
		for i := range knownTokenChecks {
			check := &knownTokenChecks[i]
			hit := false
			if check.telegram {
				hit = telegramTokenLike(s)
			} else {
				hit = mask&(1<<uint(i)) != 0
			}
			if !hit {
				continue
			}
			if next := check.re.ReplaceAllString(s, RedactionToken); next != s {
				s = next
				lower = strings.ToLower(s)
			}
		}
		if strings.Contains(s, "eyJ") {
			if next := jwtRe.ReplaceAllString(s, RedactionToken); next != s {
				s = next
				lower = strings.ToLower(s)
			}
		}
		if strings.Contains(lower, "bearer") {
			if next := bearerRe.ReplaceAllString(s, `${1}[**REDACTED**]`); next != s {
				s = next
				lower = strings.ToLower(s)
			}
		}
	}
	if r.highEntropyEnabled {
		s = r.redactHighEntropy(s)
	}
	return s
}

func telegramTokenLike(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != ':' {
			continue
		}
		j := i - 1
		for j >= 0 && s[j] >= '0' && s[j] <= '9' {
			j--
		}
		digits := i - 1 - j
		if digits < 8 || digits > 10 {
			continue
		}
		if j >= 0 && isRegexWordByte(s[j]) {
			continue
		}
		if i+1 >= len(s) {
			continue
		}
		c := s[i+1]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			return true
		}
	}
	return false
}

func isASCIIString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func isRegexWordByte(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_'
}

func (r *redactor) redactHighEntropy(s string) string {
	var b strings.Builder
	last := 0
	changed := false
	for i := 0; i < len(s); {
		if !isEntropyByte(s[i]) {
			i++
			continue
		}
		start := i
		for i < len(s) && isEntropyByte(s[i]) {
			i++
		}
		end := i
		if end-start < r.highEntropyMinLength {
			continue
		}
		tok := s[start:end]
		if shannonEntropy(tok) < r.highEntropyMinEntropy {
			continue
		}
		if isDataURIPayload(s, start) {
			continue
		}
		if !changed {
			changed = true
			b.Grow(len(s))
		}
		b.WriteString(s[last:start])
		b.WriteString(RedactionToken)
		last = end
	}
	if !changed {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

func isEntropyByte(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') ||
		(c >= '0' && c <= '9') ||
		c == '+' || c == '/' || c == '=' || c == '_' || c == '-'
}

func isDataURIPayload(s string, start int) bool {
	lo := start - 64
	if lo < 0 {
		lo = 0
	}
	return strings.HasSuffix(s[lo:start], "base64,")
}

func shannonEntropy(s string) float64 {
	if s == "" {
		return 0
	}
	var counts [256]int
	var seenBuf [64]byte
	seen := seenBuf[:0]
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x80 {
			return shannonEntropyUnicode(s)
		}
		if counts[c] == 0 {
			seen = append(seen, c)
		}
		counts[c]++
	}
	if len(seen) == 0 {
		return 0
	}
	n := float64(len(s))
	var h float64
	for _, c := range seen {
		p := float64(counts[c]) / n
		h -= p * math.Log2(p)
	}
	return h
}

func shannonEntropyUnicode(s string) float64 {
	counts := make(map[rune]int)
	for _, r := range s {
		counts[r]++
	}
	n := float64(len(s))
	var h float64
	for _, c := range counts {
		p := float64(c) / n
		h -= p * math.Log2(p)
	}
	return h
}

func (r *redactor) redactMessage(m *llm.Message, toolCalls bool) {
	switch c := m.Content.(type) {
	case string:
		m.Content = r.Redact(c)
	case []any:
		for _, item := range c {
			part, ok := item.(map[string]any)
			if !ok {
				continue
			}
			switch part["type"] {
			case "text":
				if t, ok := part["text"].(string); ok {
					part["text"] = r.Redact(t)
				}
			case "tool_calls":
				if toolCalls {
					if calls, ok := part["tool_calls"].([]any); ok {
						for _, tc := range calls {
							if cm, ok := tc.(map[string]any); ok {
								if fn, ok := cm["function"].(map[string]any); ok {
									if args, ok := fn["arguments"].(string); ok {
										fn["arguments"] = r.Redact(args)
									}
								}
							}
						}
					}
				}
			}
		}
	}
	if reas, ok := m.Reasoning.(string); ok {
		m.Reasoning = r.Redact(reas)
	}
	if toolCalls {
		for i := range m.ToolCalls {
			m.ToolCalls[i].Function.Arguments = r.Redact(m.ToolCalls[i].Function.Arguments)
		}
	}
}
