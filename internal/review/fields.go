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

func list(s string) []string {
	var out []string
	for _, w := range strings.Split(s, ",") {
		if w = strings.TrimSpace(w); w != "" {
			out = append(out, w)
		}
	}
	return out
}

// peopleIn is list for the people field, without any relationships.
func peopleIn(s string) []string {
	out := list(s)
	for i := range out {
		name, _, _ := strings.Cut(out[i], ":")
		out[i] = strings.TrimSpace(name)
	}
	return out
}

// known shows what the photos' own names say.
func known(k library.Known) fields {
	return fields{fDesc: k.Description, fTags: strings.Join(k.Tags, ", "), fPeople: strings.Join(k.People, ", ")}
}

// rebase carries what was typed over to a job for other photos. Details that
// only came from the old photos' names give way to those of the new ones.
func (f fields) rebase(from, to library.Known) fields {
	if f[fDesc] == from.Description {
		f[fDesc] = to.Description
	}
	words := func(s, kind string, from, to []string) string {
		gone, more := library.Without(from, to), library.Without(to, from)
		if len(gone)+len(more) == 0 {
			return s
		}
		var out, have []string
		for _, typed := range list(s) {
			name, _, _ := strings.Cut(typed, ":")
			w, err := filename.CleanWord(kind, name)
			if err != nil || !slices.Contains(gone, w) {
				out, have = append(out, typed), append(have, w)
			}
		}
		return strings.Join(append(out, library.Without(more, have)...), ", ")
	}
	f[fTags] = words(f[fTags], "tag", from.Tags, to.Tags)
	f[fPeople] = words(f[fPeople], "person", from.People, to.People)
	return f
}

func (f fields) details(accept bool, a library.Aliases) (library.Details, library.Relations, error) {
	people, relations, err := library.SplitPeople(list(f[fPeople]), a)
	if err != nil {
		return library.Details{}, nil, err
	}
	d := library.Details{
		Description: f[fDesc], Tags: list(f[fTags]), People: people, Album: f[fAlbum], AcceptDates: accept,
	}
	switch s := strings.TrimSpace(f[fDate]); {
	case s == "":
	case s[0] == '+' || s[0] == '-':
		shift, err := library.ParseShift(s)
		if err != nil {
			return d, nil, err
		}
		d.Shift = shift
	default:
		date, err := filename.ParseDate(strings.Replace(s, " ", "_", 1))
		if err != nil {
			return d, nil, fmt.Errorf("date: use 1998, 1998-07, 1998-07-04 or 1998-07-04_143205, or +1h to shift the clock")
		}
		d.Date = &date
	}
	return d, relations, nil
}

// owners replaces aliases with the people they stand for.
func owners(a library.Aliases, typed []string) []string {
	out := slices.Clone(typed)
	for i := range out {
		if w, err := filename.CleanWord("person", out[i]); err == nil {
			out[i] = a.Person(w)
		}
	}
	return out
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
func (w words) unknown(kind string, typed []string) []string {
	var out []string
	for _, raw := range typed {
		c, err := filename.CleanWord(kind, raw)
		if _, ok := w[c]; err == nil && !ok {
			out = append(out, c)
		}
	}
	return out
}
