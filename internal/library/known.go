package library

import (
	"slices"
	"strings"
	"unicode"

	"darkroom/internal/filename"
	"darkroom/internal/inbox"
)

// Known is what the user has already said about a photo by naming it in the
// library's format.
type Known struct {
	Description  string
	Tags, People []string
}

// Blank reports whether nothing is known.
func (k Known) Blank() bool { return k.Description == "" && len(k.Tags)+len(k.People) == 0 }

// KnownOf reads a unit's names in the inbox, including those of identical
// copies, and returns the first that says something.
func KnownOf(u *inbox.Unit) Known {
	var names []string
	for _, it := range u.Items {
		names = append(names, it.Path)
	}
	for _, it := range u.Items {
		for _, d := range it.Dups {
			names = append(names, d.Path)
		}
	}
	for _, p := range names {
		n, err := filename.Parse(p)
		if err != nil {
			continue
		}
		k := Known{n.Description, n.Tags, n.People}
		if !strings.ContainsFunc(k.Description, unicode.IsLetter) {
			k.Description = "" // "2014-03-12 14.32.05.jpg" was named by a camera app
		}
		if !k.Blank() {
			return k
		}
	}
	return Known{}
}

// Common returns what is known of every unit alike.
func Common(units []*inbox.Unit) Known {
	var out Known
	for i, u := range units {
		k := KnownOf(u)
		if i == 0 {
			out = k
			continue
		}
		if k.Description != out.Description {
			out.Description = ""
		}
		out.Tags = Without(out.Tags, Without(out.Tags, k.Tags))
		out.People = Without(out.People, Without(out.People, k.People))
	}
	return out
}

// Without returns the words of a that are not in b.
func Without(a, b []string) []string {
	return slices.DeleteFunc(slices.Clone(a), func(w string) bool { return slices.Contains(b, w) })
}

// with applies what the user typed to what one photo's name says. The user saw
// only d.Shown, so anything else in the name is kept.
func (k Known) with(d Details) Known {
	out := Known{
		Description: k.Description,
		Tags:        append(Without(k.Tags, d.Shown.Tags), d.Tags...),
		People:      append(Without(k.People, d.Shown.People), d.People...),
	}
	if d.Description != d.Shown.Description {
		out.Description = d.Description
	}
	return out
}
