package ios

import "testing"

func TestTextReplacementEndsAtTheKeyAfterIt(t *testing.T) {
	made := textReplacement{start: 3, was: "omw", now: "On my way!"}
	for _, c := range []struct {
		name             string
		p                textReplacement
		location, length int
		text             string
		want             bool
	}{
		{"space", made, 13, 0, " ", true},
		{"punctuation", made, 13, 0, ",", true},
		{"return", made, 13, 0, "\n", true},
		{"letter", made, 13, 0, "a", false},
		{"digit", made, 13, 0, "1", false},
		{"combining mark", made, 13, 0, "\u0301", false},
		{"word with its space", made, 13, 0, " a", false},
		{"deletion", made, 12, 1, "", false},
		{"elsewhere", made, 5, 0, " ", false},
		{"over text", made, 13, 2, " ", false},
		{"none made", textReplacement{}, 0, 0, " ", false},
		{"outside the basic plane", textReplacement{was: "wave", now: "\U0001F44B"}, 2, 0, " ", true},
	} {
		if got := c.p.endsAt(c.location, c.length, c.text); got != c.want {
			t.Errorf("%s: endsAt = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestTextAtCountsUTF16Units(t *testing.T) {
	if got := textAt("a\U0001F44Bomw", 3, 3); got != "omw" {
		t.Errorf("textAt = %q, want %q", got, "omw")
	}
	if got := textAt("ab", 1, 5); got != "b" {
		t.Errorf("textAt past the end = %q, want %q", got, "b")
	}
}
