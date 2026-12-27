package review

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestInput(t *testing.T) {
	typed := func(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }
	key := func(k tea.KeyType) tea.KeyMsg { return tea.KeyMsg{Type: k} }
	for _, tc := range []struct {
		name string
		keys []tea.KeyMsg
		want string // | marks the cursor
	}{
		{"typing", []tea.KeyMsg{typed("a"), {Type: tea.KeySpace, Runes: []rune{' '}}, typed("é")}, "a é|"},
		{"paste", []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune("a\nb\tc"), Paste: true}}, "a b c|"},
		{"insert", []tea.KeyMsg{typed("ac"), key(tea.KeyLeft), typed("b")}, "ab|c"},
		{"ends", []tea.KeyMsg{typed("bc"), key(tea.KeyHome), key(tea.KeyLeft), typed("a"), key(tea.KeyEnd), key(tea.KeyRight), typed("d")}, "abcd|"},
		{"backspace", []tea.KeyMsg{typed("ab"), key(tea.KeyBackspace), key(tea.KeyBackspace), key(tea.KeyBackspace)}, "|"},
		{"delete", []tea.KeyMsg{typed("ab"), key(tea.KeyDelete), key(tea.KeyHome), key(tea.KeyDelete)}, "|b"},
		{"word", []tea.KeyMsg{typed("one two  "), key(tea.KeyCtrlW)}, "one |"},
		{"by word", []tea.KeyMsg{typed("one two"), {Type: tea.KeyLeft, Alt: true}, {Type: tea.KeyLeft, Alt: true}, {Type: tea.KeyRight, Alt: true}}, "one| two"},
		{"line", []tea.KeyMsg{typed("abc"), key(tea.KeyLeft), key(tea.KeyCtrlU)}, "|c"},
		{"rest", []tea.KeyMsg{typed("abc"), key(tea.KeyCtrlA), key(tea.KeyRight), key(tea.KeyCtrlK)}, "a|"},
		{"limit", []tea.KeyMsg{typed(strings.Repeat("x", 300)), typed("y")}, strings.Repeat("x", maxTyped) + "|"},
	} {
		var in input
		for _, k := range tc.keys {
			in.key(k)
		}
		if got := string(in.text[:in.pos]) + "|" + string(in.text[in.pos:]); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	var in input
	in.SetValue("日本語 and a much longer description")
	for range len(in.text) + 1 {
		if w := ansi.StringWidth(in.view(10)); w > 10 {
			t.Errorf("%d columns wide with the cursor at %d", w, in.pos)
		}
		in.key(key(tea.KeyLeft))
	}
	if got := ansi.Strip(in.view(10)); got != "日本語 and" {
		t.Errorf("view from the start: %q", got)
	}
}
