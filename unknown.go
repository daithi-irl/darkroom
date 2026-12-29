package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"darkroom/internal/filename"
	"darkroom/internal/library"
)

// explainNoMatches says why a search by person or relationship found nothing:
// an error for someone the library has never heard of, or else notes about
// people who are known but not on any photo.
func explainNoMatches(lib string, people, relations []string) (notes []string, err error) {
	if len(people)+len(relations) == 0 {
		return nil, nil
	}
	v, err := library.LoadVocabulary(lib)
	if err != nil {
		return nil, err
	}
	for _, raw := range people {
		p, err := filename.CleanWord("person", raw)
		if err != nil {
			return nil, err
		}
		n, known := 0, false
		for _, name := range v.Aliases.Names(p) {
			if photos, ok := v.People[name]; ok {
				n, known = n+photos, true
			}
		}
		if !known {
			hint := "; darkroom people list shows everyone"
			if c := closest(p, append(v.Aliases.All(), slices.Collect(maps.Keys(v.People))...)); len(c) > 0 {
				hint = ". Did you mean: " + strings.Join(c, ", ") + "?"
			}
			return nil, fmt.Errorf("no person called %s%s", p, hint)
		}
		if n == 0 {
			if own := v.Aliases.Person(p); own != p {
				p = own + " (" + p + ")"
			}
			notes = append(notes, p+" is not on any photo yet.")
		}
	}
	r, _, _, err := library.LoadPeople(lib)
	if err != nil {
		return nil, err
	}
	for _, raw := range relations {
		w, err := filename.CleanWord("relationship", raw)
		if err != nil {
			return nil, err
		}
		who := r.Who(w)
		if !slices.ContainsFunc(who, func(p string) bool {
			return slices.ContainsFunc(v.Aliases.Names(p), func(name string) bool { return v.People[name] > 0 })
		}) {
			notes = append(notes, fmt.Sprintf("Nobody with the relationship %s is on any photo yet (%s).", w, strings.Join(who, ", ")))
		}
	}
	return notes, nil
}

// closest returns up to five known words that the user may have meant, best
// first: those with want as a part, such as june-smith for june, and likely
// typing mistakes.
func closest(want string, known []string) []string {
	score := map[string]int{}
	parts := func(s string) []string { return strings.Split(s, "-") }
	for _, k := range known {
		if slices.Contains(parts(k), want) || slices.Contains(parts(want), k) {
			score[k] = 0
			continue
		}
		// Short words are often one letter apart without being mistakes.
		limit := 1
		if len([]rune(want)) > 3 {
			limit = 2
		}
		if d := distance(want, k); d <= limit {
			score[k] = d
		}
	}
	out := slices.SortedFunc(maps.Keys(score), func(a, b string) int {
		return cmp.Or(cmp.Compare(score[a], score[b]), cmp.Compare(a, b))
	})
	return out[:min(len(out), 5)]
}

// distance counts the letters to add, remove or change to turn a into b.
func distance(a, b string) int {
	x, y := []rune(a), []rune(b)
	row := make([]int, len(y)+1)
	for j := range row {
		row[j] = j
	}
	for i := range x {
		diagonal := row[0]
		row[0] = i + 1
		for j := range y {
			change := diagonal
			if x[i] != y[j] {
				change++
			}
			diagonal = row[j+1]
			row[j+1] = min(change, row[j]+1, row[j+1]+1)
		}
	}
	return row[len(y)]
}
