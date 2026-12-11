package main

import "testing"

func TestTermScore(t *testing.T) {
	cases := []struct {
		term, text string
		want       int // 0 = must not match
	}{
		{"stri", "stripe migration", scoreWordStart},
		{"migr", "stripe migration", scoreWordStart},
		{"grat", "stripe migration", scoreSubstring},
		{"migraton", "stripe migration", scoreTypo1},  // missing letter
		{"mirgation", "stripe migration", scoreTypo1}, // swapped letters
		{"mgiraton", "stripe migration", scoreTypo2},  // two mistakes, long word
		{"mirgat", "stripe migration", scoreTypoPre},  // typo in a prefix
		{"stmig", "stripe migration", -1},             // letters in order: any subsequence score
		{"kunden", "api log review", 0},
		{"kunden", "agent", 0},
		{"xyz", "stripe migration", 0},
		{"abc", "a long text where b and much later c appear", 0}, // too spread out
		{"ab", "", 0},
		{"ab", "a b", 0}, // letters-in-order needs 3+ letters
	}
	for _, c := range cases {
		got := termScore(c.term, c.text, true)
		switch {
		case c.want == -1 && (got < scoreSubseq || got >= scoreTypo2):
			t.Errorf("termScore(%q, %q) = %d, want a subsequence score", c.term, c.text, got)
		case c.want >= 0 && got != c.want:
			t.Errorf("termScore(%q, %q) = %d, want %d", c.term, c.text, got, c.want)
		}
	}
}

func TestFuzzyScoreRanksExactAboveTypo(t *testing.T) {
	q := []string{"stripe"}
	exact := fuzzyScore(q, []field{{"stripe invoices", 1}})
	typo := fuzzyScore(q, []field{{"strpe invoices", 1}})
	title := fuzzyScore(q, []field{{"stripe invoices", 3}})
	if !(title > exact && exact > typo && typo > 0) {
		t.Fatalf("want title > exact > typo > 0, got %d %d %d", title, exact, typo)
	}
	if fuzzyScore([]string{"stripe", "kunden"}, []field{{"stripe invoices", 1}}) != 0 {
		t.Fatal("every term must match")
	}
}

func TestPinSearchFindsTypo(t *testing.T) {
	m := setup(t)
	send(m, "reserch") // typo of "research"
	if len(m.view) != 1 || m.current().Name != "researcher" {
		t.Fatalf("typo should still find the pin, found %d", len(m.view))
	}
}

func TestNoLettersInOrderInLongText(t *testing.T) {
	if termScore("stmig", "stripe migration", false) != 0 {
		t.Fatal("message fields must not use letters-in-order matching")
	}
	if termScore("migraton", "stripe migration", false) != scoreTypo1 {
		t.Fatal("typos must still match in message fields")
	}
}

func TestWholeWordTypoBeatsPrefixTypo(t *testing.T) {
	// "standp" is one letter short of "standup" but only resembles the start of "standard".
	if a, b := termScore("standp", "fde standup", true), termScore("standp", "standard questionnaire", true); a <= b {
		t.Fatalf("standup (%d) should beat standard (%d)", a, b)
	}
}
