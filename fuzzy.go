package main

import (
	"strings"
	"unicode"
)

// Fuzzy matching for the type-to-filter search.
//
// Each word of the query is a term; a row matches when every term matches at
// least one of its fields. A term matches a field, from best to worst, as:
//
//	substring at a word start  "stri"     → "Stripe migration"
//	substring anywhere         "grat"     → "migration"
//	a word with a typo         "migraton" → "migration"   (1 edit; 2 for 8+ letters)
//	letters in order, close    "stmig"    → "stripe migration"  (names, titles, tags only)
//
// The row's score is the sum over terms of (best match × field weight), so
// rows that match in their name or title, and match exactly, come first.

type field struct {
	text   string // already folded with fold()
	weight int
}

const (
	scoreWordStart = 100
	scoreSubstring = 80
	scoreTypo1     = 50
	scoreTypoPre   = 45 // one typo against the start of a longer word
	scoreTypo2     = 35
	scoreSubseq    = 10 // plus up to 20 for a compact match; stays below scoreTypo2
)

// fuzzyScore returns 0 when some term matches no field.
func fuzzyScore(terms []string, fields []field) int {
	total := 0
	for _, t := range terms {
		best := 0
		for _, f := range fields {
			if s := termScore(t, f.text, f.weight >= 2) * f.weight; s > best {
				best = s
			}
		}
		if best == 0 {
			return 0
		}
		total += best
	}
	return total
}

// Letters-in-order matching is only tried in short fields (names, titles, tags,
// descriptions): in long message text it matches by accident.
func termScore(term, text string, subseq bool) int {
	if term == "" || text == "" {
		return 0
	}
	if i := strings.Index(text, term); i >= 0 {
		for ; i >= 0; i = nextIndex(text, term, i) {
			if i == 0 || !isWordRune(lastRune(text[:i])) {
				return scoreWordStart
			}
		}
		return scoreSubstring
	}
	tr := []rune(term)
	best := 0
	if len(tr) >= 4 {
		maxDist := 1
		if len(tr) >= 8 {
			maxDist = 2
		}
		for _, w := range words(text) {
			d, prefix := typoDistance(tr, w, maxDist), false
			if wr := len(w); d > maxDist && wr > len(tr) {
				d, prefix = typoDistance(tr, w[:len(tr)], maxDist), true // "mirgat" → "migration"
			}
			switch {
			case d > maxDist:
				// too far
			case d == 1 && !prefix:
				return scoreTypo1
			case d == 1 && best < scoreTypoPre:
				best = scoreTypoPre
			case d == 2 && best < scoreTypo2:
				best = scoreTypo2
			}
		}
	}
	if best > 0 {
		return best
	}
	if subseq && len(tr) >= 3 {
		if span := subseqSpan(tr, []rune(text)); span > 0 && span <= 2*len(tr) {
			bonus := 20 - (span - len(tr))
			if bonus < 0 {
				bonus = 0
			}
			return scoreSubseq + bonus
		}
	}
	return 0
}

func nextIndex(text, term string, from int) int {
	j := strings.Index(text[from+1:], term)
	if j < 0 {
		return -1
	}
	return from + 1 + j
}

func lastRune(s string) rune {
	r := []rune(s)
	return r[len(r)-1]
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func words(s string) [][]rune {
	var out [][]rune
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return !isWordRune(r) }) {
		out = append(out, []rune(w))
	}
	return out
}

// subseqSpan is the length of the shortest stretch of text that contains the
// term's letters in order, or 0 if there is none.
func subseqSpan(term, text []rune) int {
	best := 0
	for start := 0; start < len(text); start++ {
		if text[start] != term[0] {
			continue
		}
		j, i := 1, start+1
		for ; i < len(text) && j < len(term); i++ {
			if text[i] == term[j] {
				j++
			}
		}
		if j < len(term) {
			break // no later start can finish either
		}
		if span := i - start; best == 0 || span < best {
			best = span
		}
	}
	return best
}

// typoDistance is the edit distance (insert, delete, substitute, swap two
// neighbours), or max+1 as soon as it is known to exceed max.
func typoDistance(a, b []rune, max int) int {
	if d := len(a) - len(b); d > max || -d > max {
		return max + 1
	}
	prev2 := make([]int, len(b)+1)
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		rowMin := cur[0]
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			v := min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				v = min(v, prev2[j-2]+1)
			}
			cur[j] = v
			rowMin = min(rowMin, v)
		}
		if rowMin > max {
			return max + 1
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(b)]
}
