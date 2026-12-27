package middlewares

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	repetitionCheckInterval = 24
	maxWordUnitWidth        = 48
	maxCharPeriod           = 16
	minCharPeriodTail       = 64
	repetitionPreviewChars  = 120

	defaultLoopRepeatThreshold = 5
	defaultLoopMinUnitChars    = 12
	defaultLoopMaxUnitChars    = 400
	defaultLoopWindowChars     = 8192
	contentRepeatExtra         = 2
)

type repetitionConfig struct {
	MinUnitChars int
	MaxUnitChars int
	MinRepeats   int
	WindowChars  int
}

type repetitionHit struct {
	Source  string
	Kind    string
	Unit    string
	Repeats int
}

func normalizeRepetitionConfig(cfg repetitionConfig) repetitionConfig {
	if cfg.MinUnitChars <= 0 {
		cfg.MinUnitChars = defaultLoopMinUnitChars
	}
	if cfg.MaxUnitChars < cfg.MinUnitChars {
		cfg.MaxUnitChars = defaultLoopMaxUnitChars
	}
	if cfg.MinRepeats <= 0 {
		cfg.MinRepeats = defaultLoopRepeatThreshold
	}
	if cfg.WindowChars <= 0 {
		cfg.WindowChars = defaultLoopWindowChars
	}
	return cfg
}

type repetitionDetector struct {
	cfg        repetitionConfig
	source     string
	buf        []byte
	runeCount  int
	sinceCheck int
}

func newRepetitionDetector(source string, cfg repetitionConfig) *repetitionDetector {
	return &repetitionDetector{cfg: normalizeRepetitionConfig(cfg), source: source}
}

func (d *repetitionDetector) Append(s string) (repetitionHit, bool) {
	if s == "" {
		return repetitionHit{}, false
	}
	d.buf = append(d.buf, s...)
	n := utf8.RuneCountInString(s)
	d.runeCount += n
	d.sinceCheck += n
	if d.runeCount > d.cfg.WindowChars {
		excess := d.runeCount - d.cfg.WindowChars
		start := 0
		for removed := 0; removed < excess && start < len(d.buf); removed++ {
			_, size := utf8.DecodeRune(d.buf[start:])
			if size <= 0 {
				size = 1
			}
			start += size
		}
		d.buf = append(d.buf[:0], d.buf[start:]...)
		d.runeCount = d.cfg.WindowChars
	}
	if d.sinceCheck < repetitionCheckInterval && !endsWithBoundary(s) {
		return repetitionHit{}, false
	}
	d.sinceCheck = 0
	return detectRepeatedText(d.source, string(d.buf), d.cfg)
}

func (d *repetitionDetector) Reset() {
	d.buf = d.buf[:0]
	d.runeCount = 0
	d.sinceCheck = 0
}

func endsWithBoundary(s string) bool {
	s = strings.TrimRight(s, " \t\r")
	if s == "" {
		return false
	}
	switch s[len(s)-1] {
	case '\n', '.', '!', '?', ';':
		return true
	}
	return false
}

func detectRepeatedText(source, text string, cfg repetitionConfig) (repetitionHit, bool) {
	cfg = normalizeRepetitionConfig(cfg)
	if strings.TrimSpace(text) == "" {
		return repetitionHit{}, false
	}
	if hit, ok := detectRepeatedLines(source, text, cfg); ok {
		return hit, true
	}
	if hit, ok := detectRepeatedSentences(source, text, cfg); ok {
		return hit, true
	}
	if hit, ok := detectRepeatedWords(source, text, cfg); ok {
		return hit, true
	}
	if hit, ok := detectRepeatedChars(source, text, cfg); ok {
		return hit, true
	}
	return repetitionHit{}, false
}

type normRuneIter struct {
	s            string
	i            int
	pendingSpace bool
	started      bool
}

func (it *normRuneIter) next() (rune, bool) {
	for it.i < len(it.s) {
		r, w := utf8.DecodeRuneInString(it.s[it.i:])
		if unicode.IsSpace(r) {
			it.i += w
			if it.started {
				it.pendingSpace = true
			}
			continue
		}
		if it.pendingSpace {
			it.pendingSpace = false
			return ' ', true
		}
		it.started = true
		it.i += w
		return unicode.ToLower(r), true
	}
	return 0, false
}

func normalizedEqual(a, b string) bool {
	if a == b {
		return true
	}
	if handled, equal := asciiNormalizedEqual(a, b); handled {
		return equal
	}
	ia := normRuneIter{s: a}
	ib := normRuneIter{s: b}
	for {
		ra, oka := ia.next()
		rb, okb := ib.next()
		if oka != okb {
			return false
		}
		if !oka {
			return true
		}
		if ra != rb {
			return false
		}
	}
}

func asciiNormalizedEqual(a, b string) (bool, bool) {
	if len(a) != len(b) {
		return false, false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca >= utf8.RuneSelf || cb >= utf8.RuneSelf {
			return false, false
		}
		if ca == cb {
			continue
		}
		if asciiLowerByte(ca) == asciiLowerByte(cb) {
			continue
		}
		aSpace := asciiSpaceByte(ca)
		bSpace := asciiSpaceByte(cb)
		if aSpace && bSpace {
			continue
		}
		if !aSpace && !bSpace {
			return true, false
		}
		return false, false
	}
	return true, true
}

func asciiLowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

func asciiSpaceByte(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\v', '\f', '\r':
		return true
	}
	return false
}

func asciiForbiddenUnitWhitespace(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r':
		return true
	}
	return false
}

type unitRunScanner struct {
	cfg repetitionConfig

	bestCount int
	bestRaw   string

	curStart   string
	curCount   int
	curHas     bool
	curNorm    string
	curChecked bool
	curValid   bool
}

func newUnitRunScanner(cfg repetitionConfig) *unitRunScanner {
	return &unitRunScanner{cfg: cfg}
}

func (s *unitRunScanner) add(raw string) {
	if s.curHas && normalizedEqual(s.curStart, raw) {
		s.curCount++
	} else {
		s.curStart = raw
		s.curHas = true
		s.curCount = 1
		s.curChecked = false
		s.curValid = false
		s.curNorm = ""
	}
	if s.curCount < s.cfg.MinRepeats || s.curCount <= s.bestCount {
		return
	}
	if !s.curChecked {
		s.curChecked = true
		norm := normalizeUnit(s.curStart)
		s.curNorm = norm
		s.curValid = meaningfulUnit(norm, s.cfg) && utf8.RuneCountInString(norm) <= s.cfg.MaxUnitChars
	}
	if s.curValid {
		s.bestCount = s.curCount
		s.bestRaw = s.curStart
	}
}

func (s *unitRunScanner) result(source, kind string) (repetitionHit, bool) {
	if s.bestCount < s.cfg.MinRepeats {
		return repetitionHit{}, false
	}
	return repetitionHit{Source: source, Kind: kind, Unit: previewUnit(s.bestRaw), Repeats: s.bestCount}, true
}

func detectRepeatedLines(source, text string, cfg repetitionConfig) (repetitionHit, bool) {
	if !strings.Contains(text, "\n") {
		return repetitionHit{}, false
	}
	scanner := newUnitRunScanner(cfg)
	start := 0
	for {
		idx := strings.IndexByte(text[start:], '\n')
		if idx < 0 {
			scanner.add(text[start:])
			break
		}
		scanner.add(text[start : start+idx])
		start += idx + 1
	}
	return scanner.result(source, "line")
}

func detectRepeatedSentences(source, text string, cfg repetitionConfig) (repetitionHit, bool) {
	if !strings.ContainsAny(text, ".!?;\n") {
		return repetitionHit{}, false
	}
	scanner := newUnitRunScanner(cfg)
	flush := func(s string) {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			scanner.add(trimmed)
		}
	}
	start := 0
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\n':
			flush(text[start:i])
			start = i + 1
		case '.', '!', '?', ';':
			flush(text[start : i+1])
			start = i + 1
		}
	}
	flush(text[start:])
	return scanner.result(source, "sentence")
}

func detectRepeatedWords(source, text string, cfg repetitionConfig) (repetitionHit, bool) {
	var fixed [maxWordUnitWidth + 1]string
	collector := wordTokenCollector{text: text, pos: len(text), tokens: fixed[:0]}
	for width := 1; width <= maxWordUnitWidth; width++ {
		if !collector.ensure(width + 1) {
			break
		}
		if !tokenEqualFold(collector.tokens[0], collector.tokens[width]) {
			continue
		}
		if !collector.ensure(width * cfg.MinRepeats) {
			break
		}
		count := 1
		for k := 1; ; k++ {
			if !collector.ensure((k + 1) * width) {
				break
			}
			base := k * width
			match := true
			for i := 0; i < width; i++ {
				if !tokenEqualFold(collector.tokens[i], collector.tokens[base+i]) {
					match = false
					break
				}
			}
			if !match {
				break
			}
			count++
		}
		if count < cfg.MinRepeats {
			continue
		}
		unitWords := make([]string, width)
		for i := 0; i < width; i++ {
			unitWords[i] = strings.ToLower(collector.tokens[width-1-i])
		}
		unitText := strings.Join(unitWords, " ")
		if !meaningfulWordUnit(unitWords, unitText, cfg) {
			continue
		}
		if len(unitText) > cfg.MaxUnitChars {
			continue
		}
		return repetitionHit{Source: source, Kind: "words", Unit: previewUnit(unitText), Repeats: count}, true
	}
	return repetitionHit{}, false
}

type wordTokenCollector struct {
	text   string
	pos    int
	tokens []string
}

func (c *wordTokenCollector) next() (string, bool) {
	for c.pos > 0 {
		if b := c.text[c.pos-1]; b < utf8.RuneSelf {
			if asciiSpaceByte(b) {
				c.pos--
				continue
			}
			break
		}
		r, size := utf8.DecodeLastRuneInString(c.text[:c.pos])
		if !unicode.IsSpace(r) {
			break
		}
		c.pos -= size
	}
	if c.pos == 0 {
		return "", false
	}
	end := c.pos
	for c.pos > 0 {
		if b := c.text[c.pos-1]; b < utf8.RuneSelf {
			if asciiSpaceByte(b) {
				break
			}
			c.pos--
			continue
		}
		r, size := utf8.DecodeLastRuneInString(c.text[:c.pos])
		if unicode.IsSpace(r) {
			break
		}
		c.pos -= size
	}
	return c.text[c.pos:end], true
}

func (c *wordTokenCollector) ensure(k int) bool {
	for len(c.tokens) < k {
		tok, ok := c.next()
		if !ok {
			return false
		}
		c.tokens = append(c.tokens, tok)
	}
	return true
}

func tokenEqualFold(a, b string) bool {
	if a == b {
		return true
	}
	if len(a) != len(b) {
		return strings.ToLower(a) == strings.ToLower(b)
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca >= utf8.RuneSelf || cb >= utf8.RuneSelf {
			return strings.ToLower(a) == strings.ToLower(b)
		}
		if asciiLowerByte(ca) != asciiLowerByte(cb) {
			return false
		}
	}
	return true
}

func detectRepeatedChars(source, text string, cfg repetitionConfig) (repetitionHit, bool) {
	if len(text) < minCharPeriodTail {
		return repetitionHit{}, false
	}
	if c := text[len(text)-1]; c < utf8.RuneSelf && asciiForbiddenUnitWhitespace(c) {
		return repetitionHit{}, false
	}
	minPeriod := cfg.MinUnitChars
	if minPeriod < 1 {
		minPeriod = 1
	}
	if minPeriod > maxCharPeriod {
		return repetitionHit{}, false
	}
	maxThreshold := maxCharPeriod * cfg.MinRepeats
	exactRunes := false
	n := len(text)
	if n < 4*maxThreshold || n < 4*minCharPeriodTail {
		n = utf8.RuneCountInString(text)
		exactRunes = true
	}
	if n < minCharPeriodTail || n < cfg.MinRepeats {
		return repetitionHit{}, false
	}
	tailLimit := maxCharPeriod * (cfg.MinRepeats + 1)
	tailStart := len(text) - tailLimit
	if tailStart < 0 {
		tailStart = 0
	}
	asciiTail := true
	for i := tailStart; i < len(text); i++ {
		if text[i] >= utf8.RuneSelf {
			asciiTail = false
			break
		}
	}
	if asciiTail {
		tail := text[tailStart:]
		m := len(tail)
		for period := minPeriod; period <= maxCharPeriod; period++ {
			if n < period*cfg.MinRepeats {
				break
			}
			if m < period {
				break
			}
			unit := tail[m-period:]
			if asciiUnitForbiddenWhitespace(unit) || !asciiUnitHasLetterOrDigit(unit) {
				continue
			}
			count := 1
			for start := m - 2*period; start >= 0; start -= period {
				if !asciiFoldEqual(tail[start:start+period], unit) {
					break
				}
				count++
			}
			if count < cfg.MinRepeats {
				continue
			}
			unitText := strings.ToLower(string(unit))
			if len(unitText) > cfg.MaxUnitChars {
				continue
			}
			return repetitionHit{Source: source, Kind: "chars", Unit: previewUnit(unitText), Repeats: countCharRepeats(text, []rune(unitText))}, true
		}
		return repetitionHit{}, false
	}

	if !exactRunes {
		n = utf8.RuneCountInString(text)
	}
	if n < minCharPeriodTail || n < cfg.MinRepeats {
		return repetitionHit{}, false
	}
	runes := lowerTailRunes(text, tailLimit)
	m := len(runes)
	for period := minPeriod; period <= maxCharPeriod; period++ {
		if n < period*cfg.MinRepeats {
			break
		}
		if m < period {
			break
		}
		unit := runes[m-period:]
		if unitHasWhitespace(unit) {
			continue
		}
		hasLetterOrDigit := false
		for _, r := range unit {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				hasLetterOrDigit = true
				break
			}
		}
		if !hasLetterOrDigit {
			continue
		}
		count := 1
		for start := m - 2*period; start >= 0; start -= period {
			if !equalRunes(runes[start:start+period], unit) {
				break
			}
			count++
		}
		if count < cfg.MinRepeats {
			continue
		}
		unitText := string(unit)
		if len(unitText) > cfg.MaxUnitChars {
			continue
		}
		return repetitionHit{Source: source, Kind: "chars", Unit: previewUnit(unitText), Repeats: countCharRepeats(text, unit)}, true
	}
	return repetitionHit{}, false
}

func countCharRepeats(text string, unit []rune) int {
	period := len(unit)
	if period == 0 {
		return 0
	}
	buf := make([]rune, period)
	count := 0
	end := len(text)
	for {
		start := end
		for j := period - 1; j >= 0; j-- {
			if start == 0 {
				return count
			}
			r, size := utf8.DecodeLastRuneInString(text[:start])
			start -= size
			buf[j] = unicode.ToLower(r)
		}
		if !equalRunes(buf, unit) {
			return count
		}
		count++
		end = start
	}
}

func asciiUnitForbiddenWhitespace(unit string) bool {
	for i := 0; i < len(unit); i++ {
		if asciiForbiddenUnitWhitespace(unit[i]) {
			return true
		}
	}
	return false
}

func asciiUnitHasLetterOrDigit(unit string) bool {
	for i := 0; i < len(unit); i++ {
		c := unit[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			return true
		}
	}
	return false
}

func asciiFoldEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		if asciiLowerByte(a[i]) != asciiLowerByte(b[i]) {
			return false
		}
	}
	return true
}

func lowerTailRunes(text string, maxRunes int) []rune {
	if maxRunes <= 0 {
		return nil
	}
	start := len(text)
	count := 0
	for start > 0 && count < maxRunes {
		_, size := utf8.DecodeLastRuneInString(text[:start])
		if size <= 0 {
			break
		}
		start -= size
		count++
	}
	return []rune(strings.ToLower(text[start:]))
}

func unitHasWhitespace(unit []rune) bool {
	for _, r := range unit {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			return true
		}
	}
	return false
}

func meaningfulUnit(s string, cfg repetitionConfig) bool {
	if utf8.RuneCountInString(s) < cfg.MinUnitChars {
		return false
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func meaningfulWordUnit(words []string, text string, cfg repetitionConfig) bool {
	if !meaningfulUnit(text, cfg) {
		return false
	}
	if len(words) <= 1 {
		return true
	}
	for _, w := range words[1:] {
		if w != words[0] {
			return true
		}
	}
	return false
}

func normalizeUnit(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func previewUnit(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) > repetitionPreviewChars {
		return string(runes[:repetitionPreviewChars]) + "…"
	}
	return s
}

func equalWords(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalRunes(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func formatRepetitionHit(hit repetitionHit) string {
	return fmt.Sprintf("repetitive %s output detected: the same %s repeated %d times (%q)",
		hit.Source, repetitionUnitLabel(hit), hit.Repeats, hit.Unit)
}

func repetitionUnitLabel(hit repetitionHit) string {
	switch hit.Kind {
	case "words":
		return fmt.Sprintf("%d-word unit", len(strings.Fields(hit.Unit)))
	case "line":
		return "line"
	case "sentence":
		return "sentence"
	case "chars":
		return "character block"
	default:
		return "unit"
	}
}
