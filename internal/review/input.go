package review

import (
	"slices"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const maxTyped = 200 // characters in one field

var cursorS = lipgloss.NewStyle().Reverse(true)

// input is a one-line text box.
type input struct {
	text []rune
	pos  int // where the next character goes
}

func (in *input) Value() string { return string(in.text) }

// SetValue replaces the text and puts the cursor at the end.
func (in *input) SetValue(s string) {
	in.text, in.pos = nil, 0
	in.insert([]rune(s))
}

func (in *input) CursorEnd() { in.pos = len(in.text) }

func (in *input) insert(rs []rune) {
	rs = slices.Clone(rs)
	for i, r := range rs { // pasted text may hold line breaks
		if unicode.IsControl(r) {
			rs[i] = ' '
		}
	}
	rs = rs[:max(0, min(len(rs), maxTyped-len(in.text)))]
	in.text = slices.Insert(in.text, in.pos, rs...)
	in.pos += len(rs)
}

// cut removes the text between two positions.
func (in *input) cut(from, to int) {
	in.text = slices.Delete(in.text, from, to)
	in.pos = from
}

func (in *input) wordLeft() int {
	i := in.pos
	for i > 0 && in.text[i-1] == ' ' {
		i--
	}
	for i > 0 && in.text[i-1] != ' ' {
		i--
	}
	return i
}

func (in *input) wordRight() int {
	i := in.pos
	for i < len(in.text) && in.text[i] == ' ' {
		i++
	}
	for i < len(in.text) && in.text[i] != ' ' {
		i++
	}
	return i
}

func (in *input) key(k tea.KeyMsg) {
	end := len(in.text)
	switch k.String() {
	case "left", "ctrl+b":
		in.pos = max(in.pos-1, 0)
	case "right", "ctrl+f":
		in.pos = min(in.pos+1, end)
	case "home", "ctrl+a":
		in.pos = 0
	case "end", "ctrl+e":
		in.pos = end
	case "alt+left", "ctrl+left", "alt+b":
		in.pos = in.wordLeft()
	case "alt+right", "ctrl+right", "alt+f":
		in.pos = in.wordRight()
	case "backspace", "ctrl+h":
		in.cut(max(in.pos-1, 0), in.pos)
	case "delete", "ctrl+d":
		in.cut(in.pos, min(in.pos+1, end))
	case "alt+backspace", "ctrl+w":
		in.cut(in.wordLeft(), in.pos)
	case "alt+delete", "alt+d":
		in.cut(in.pos, in.wordRight())
	case "ctrl+u":
		in.cut(0, in.pos)
	case "ctrl+k":
		in.cut(in.pos, end)
	default:
		if (k.Type == tea.KeyRunes || k.Type == tea.KeySpace) && !k.Alt {
			in.insert(k.Runes)
		}
	}
}

// view draws the text with its cursor, showing the part around the cursor if
// it is wider than the space.
func (in *input) view(width int) string {
	at, after := " ", ""
	if in.pos < len(in.text) {
		at, after = string(in.text[in.pos]), string(in.text[in.pos+1:])
	}
	before := in.text[:in.pos]
	for len(before) > 0 && ansi.StringWidth(string(before)+at) > width {
		before = before[1:]
	}
	room := width - ansi.StringWidth(string(before)+at)
	return string(before) + cursorS.Render(at) + ansi.Truncate(after, max(room, 0), "")
}
