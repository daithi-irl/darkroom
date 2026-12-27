package review

import (
	"fmt"
	"slices"
	"strings"

	"darkroom/internal/filename"
	"darkroom/internal/library"
)

// The editable fields, in screen order.
const (
	fDesc = iota
	fTags
	fPeople
	fAlbum
	fDate
	nFields
)

var labels = [nFields]string{"Description", "Tags", "People", "Album", "Date"}

type fields [nFields]string

func (f fields) blank() bool { return f == fields{} }

func list(s string) []string {
	var out []string
	for _, w := range strings.Split(s, ",") {
		if w = strings.TrimSpace(w); w != "" {
			out = append(out, w)
		}
	}
	return out
}

func (f fields) details(accept bool) (library.Details, error) {
	d := library.Details{
		Description: f[fDesc], Tags: list(f[fTags]), People: list(f[fPeople]), Album: f[fAlbum], AcceptDates: accept,
	}
	switch s := strings.TrimSpace(f[fDate]); {
	case s == "":
	case s[0] == '+' || s[0] == '-':
		shift, err := library.ParseShift(s)
		if err != nil {
			return d, err
		}
		d.Shift = shift
	default:
		date, err := filename.ParseDate(strings.Replace(s, " ", "_", 1))
		if err != nil {
			return d, fmt.Errorf("date: use 1998, 1998-07, 1998-07-04 or 1998-07-04_143205, or +1h to shift the clock")
		}
		d.Date = &date
	}
	return d, nil
}

// words is a completion source: each known word and how often it is used.
type words map[string]int

// complete suggests known words for the text being typed, best first.
func (w words) complete(typed string, except []string) []string {
	typed = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(typed), " ", "-"))
	typed = strings.TrimPrefix(typed, "@")
	if typed == "" {
		return nil
	}
	var out []string
	for k := range w {
		if strings.Contains(strings.ReplaceAll(k, " ", "-"), typed) && !slices.Contains(except, k) {
			out = append(out, k)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		pa, pb := strings.HasPrefix(a, typed), strings.HasPrefix(b, typed)
		if pa != pb {
			if pa {
				return -1
			}
			return 1
		}
		if w[a] != w[b] {
			return w[b] - w[a]
		}
		return strings.Compare(a, b)
	})
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

// unknown returns the words in a list that have not been used before, which
// is often a typing mistake.
func (w words) unknown(kind, s string) []string {
	var out []string
	for _, raw := range list(s) {
		c, err := filename.CleanWord(kind, raw)
		if _, ok := w[c]; err == nil && !ok {
			out = append(out, c)
		}
	}
	return out
}
