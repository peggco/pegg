package search

import (
	"sort"
	"strings"
	"unicode"
)

const (
	scoreMatch        = 16
	scoreGapStart     = -10
	scoreGapExtension = -2
	bonusBoundary     = 8
	bonusCamel        = 6
	bonusConsecutive  = 4
	bonusFirstChar    = 10
	bonusExactMatch   = 20
	bonusPrefixMatch  = 10
)

type Match struct {
	Score     int
	Positions []int
}

func Score(query, text string) int {
	if query == "" {
		return 0
	}
	if score, matched, ok := scoreMatchASCII(query, text, nil); ok {
		if !matched {
			return -1
		}
		return score
	}
	m := findBestMatch(query, text)
	if m == nil {
		return -1
	}
	return m.Score
}

func Find(query string, items []string) []Match {
	if query == "" {
		result := make([]Match, len(items))
		for i := range items {
			result[i] = Match{Score: 0}
		}
		return result
	}
	q := strings.ToLower(query)
	result := make([]Match, 0, len(items))
	var posBuf [64]int
	var scratch []int
	if len(q) <= len(posBuf) {
		scratch = posBuf[:len(q)]
	} else {
		scratch = make([]int, len(q))
	}
	for _, item := range items {
		positions := scratch
		score, matched, ok := scoreMatchASCII(q, item, positions)
		if !ok {
			m := findBestMatch(q, item)
			if m != nil {
				result = append(result, *m)
			}
			continue
		}
		if !matched {
			continue
		}
		mPositions := make([]int, len(positions))
		copy(mPositions, positions)
		result = append(result, Match{Score: score, Positions: mPositions})
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Score > result[j].Score
	})
	return result
}

func Filter[T any](query string, items []T, getFields func(T) []string) []T {
	if query == "" {
		out := make([]T, len(items))
		copy(out, items)
		return out
	}
	q := strings.ToLower(query)

	type entry struct {
		item  T
		tier  int
		score int
	}
	entries := make([]entry, 0, len(items))
	for _, item := range items {
		primary, secondary := -1, -1
		for i, field := range getFields(item) {
			score, matched, ok := scoreMatchASCII(q, field, nil)
			if !ok {
				m := findBestMatch(q, field)
				if m == nil {
					continue
				}
				score, matched = m.Score, true
			}
			if !matched {
				continue
			}
			if i == 0 {
				if score > primary {
					primary = score
				}
			} else if score > secondary {
				secondary = score
			}
		}
		switch {
		case primary >= 0:
			entries = append(entries, entry{item: item, tier: 0, score: primary})
		case secondary >= 0:
			entries = append(entries, entry{item: item, tier: 1, score: secondary})
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].tier != entries[j].tier {
			return entries[i].tier < entries[j].tier
		}
		return entries[i].score > entries[j].score
	})

	out := make([]T, len(entries))
	for i, e := range entries {
		out[i] = e.item
	}
	return out
}

func scoreMatchASCII(query, text string, positions []int) (int, bool, bool) {
	qLen := len(query)
	if qLen == 0 {
		return 0, true, true
	}
	for i := 0; i < qLen; i++ {
		if query[i] >= 0x80 {
			return 0, false, false
		}
	}
	if qLen > len(text) {
		return 0, false, true
	}
	score := 0
	prevPos := -1
	firstPos := -1
	lastPos := -1
	ti := 0
	for qi := 0; qi < qLen; qi++ {
		target := asciiLowerByte(query[qi])
		found := false
		for ti < len(text) {
			c := text[ti]
			if c >= 0x80 {
				return 0, false, false
			}
			if asciiLowerByte(c) == target {
				pos := ti
				if qi == 0 {
					firstPos = pos
					score += scoreMatch + bonusFirstChar
				} else {
					score += scoreMatch + gapCost(prevPos, pos) + calculateCharBonusASCII(text, pos)
				}
				if positions != nil {
					positions[qi] = pos
				}
				prevPos = pos
				lastPos = pos
				ti++
				found = true
				break
			}
			ti++
		}
		if !found {
			return 0, false, true
		}
	}
	if len(text) == qLen {
		score += bonusExactMatch
	} else if firstPos == 0 && lastPos < qLen {
		score += bonusPrefixMatch
	}
	return score, true, true
}

func asciiLowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

func isDelimiterByte(c byte) bool {
	switch c {
	case '-', '_', '/', '\\', '.', ' ', '\t':
		return true
	}
	return false
}

func calculateCharBonusASCII(text string, pos int) int {
	if pos == 0 {
		return bonusFirstChar
	}
	prev := text[pos-1]
	curr := text[pos]
	if curr >= 'A' && curr <= 'Z' && prev >= 'a' && prev <= 'z' {
		return bonusCamel
	}
	if isDelimiterByte(prev) {
		return bonusBoundary
	}
	if pos >= 2 && isDelimiterByte(text[pos-2]) {
		return bonusBoundary
	}
	if prev == curr {
		return bonusConsecutive
	}
	return 0
}

func findBestMatch(query, text string) *Match {
	qRunes := []rune(strings.ToLower(query))
	tRunesLower := []rune(strings.ToLower(text))
	tRunesOriginal := []rune(text)
	qLen := len(qRunes)
	tLen := len(tRunesLower)

	if qLen == 0 {
		return &Match{Score: 0}
	}
	if qLen > tLen {
		return nil
	}

	positions := make([]int, 0, qLen)
	ti := 0
	for _, qr := range qRunes {
		found := false
		for ; ti < tLen; ti++ {
			if tRunesLower[ti] == qr {
				positions = append(positions, ti)
				ti++
				found = true
				break
			}
		}
		if !found {
			return nil
		}
	}

	score := 0
	for qi, pos := range positions {
		score += scoreMatch
		if qi == 0 {
			score += bonusFirstChar
		} else {
			score += gapCost(positions[qi-1], pos)
			score += calculateCharBonus(tRunesOriginal, pos)
		}
	}

	m := &Match{Score: score, Positions: positions}

	if qLen == tLen {
		m.Score += bonusExactMatch
	} else if positions[0] == 0 && positions[len(positions)-1] < qLen {
		m.Score += bonusPrefixMatch
	}

	return m
}

func gapCost(prevPos, currPos int) int {
	gap := currPos - prevPos - 1
	if gap <= 0 {
		return 0
	}
	penalty := scoreGapStart
	if gap > 1 {
		penalty += scoreGapExtension * (gap - 1)
	}
	return penalty
}

func calculateCharBonus(text []rune, pos int) int {
	if pos == 0 {
		return bonusFirstChar
	}

	prev := text[pos-1]
	curr := text[pos]

	if unicode.IsUpper(curr) && unicode.IsLower(prev) {
		return bonusCamel
	}

	if isDelimiter(prev) {
		return bonusBoundary
	}

	if pos >= 2 && isDelimiter(text[pos-2]) {
		return bonusBoundary
	}

	if prev == curr {
		return bonusConsecutive
	}

	return 0
}

func isDelimiter(r rune) bool {
	switch r {
	case '-', '_', '/', '\\', '.', ' ', '\t':
		return true
	}
	return false
}
