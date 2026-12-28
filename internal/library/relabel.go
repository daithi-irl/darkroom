package library

import (
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"darkroom/internal/filename"
	"darkroom/internal/media"
)

// Rename is one planned change of name within the library.
type Rename struct{ From, To string }

// Photos lists the library's files whose names follow the format, and the
// paths of those that do not.
func Photos(root string) (map[string]filename.Name, []string, error) {
	l, err := media.Walk(root)
	if err != nil {
		return nil, nil, err
	}
	out := map[string]filename.Name{}
	var foreign []string
	for _, f := range l.Files {
		n, err := filename.Parse(f.Path)
		if err != nil {
			foreign = append(foreign, f.Path)
			continue
		}
		out[f.Path] = n
	}
	return out, foreign, nil
}

// PlanRelabel works out new names after applying change to the photos in only,
// or with all to every photo in the library. Files sharing a name, such as a Live Photo, stay
// together. Nothing is renamed yet.
func PlanRelabel(root string, all bool, only []string, change func(*filename.Name)) ([]Rename, error) {
	photos, _, err := Photos(root)
	if err != nil {
		return nil, err
	}
	chosen := map[string]bool{}
	for _, p := range only {
		chosen[noExt(p)] = true
	}
	sets := map[string][]string{}
	for p := range photos {
		if key := noExt(p); all || chosen[key] {
			sets[key] = append(sets[key], p)
		}
	}
	keys := make([]string, 0, len(sets))
	for k := range sets {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	partner, err := unfinished(root)
	if err != nil {
		return nil, err
	}

	n := namer{root: root, used: map[string]map[string]bool{}}
	var plan []Rename
	for _, k := range keys {
		files := sets[k]
		slices.Sort(files)
		old := photos[files[0]]
		name := old
		name.Tags, name.People = slices.Clone(old.Tags), slices.Clone(old.People)
		change(&name)
		name, err := name.Normalize()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(files[0]), err)
		}
		if reflect.DeepEqual(name, old) {
			continue
		}
		dir := filepath.Dir(files[0])
		used, err := n.names(dir)
		if err != nil {
			return nil, err
		}
		for {
			var stem string
			var step []Rename
			for _, f := range files {
				name.Ext = photos[f].Ext
				s, err := name.Format()
				if err != nil {
					return nil, fmt.Errorf("%s: %w", filepath.Base(f), err)
				}
				stem = strings.TrimSuffix(s, filepath.Ext(s))
				step = append(step, Rename{f, filepath.Join(dir, s)})
			}
			// A name in use is still right for the rest of a Live Photo whose
			// first part got it before a renaming was cut short.
			if !used[fold(stem)] || (partner[k] == noExt(step[0].To) && !anyExists(step)) {
				used[fold(stem)] = true
				plan = append(plan, step...)
				break
			}
			name.Seq = max(name.Seq+1, 2)
		}
	}
	return plan, nil
}

// unfinished returns where the latest change, if it was a renaming, moved each
// name to. Extensions are left out, so it also covers files not moved yet.
func unfinished(root string) (map[string]string, error) {
	history, err := History(root)
	if err != nil || len(history) == 0 {
		return nil, err
	}
	out := map[string]string{}
	for _, r := range history[len(history)-1].Records {
		if r.Op != opRenamed {
			continue
		}
		if there, err := exists(r.To); err != nil {
			return nil, err
		} else if there {
			out[noExt(r.From)] = noExt(r.To)
		}
	}
	return out, nil
}

func anyExists(step []Rename) bool {
	return slices.ContainsFunc(step, func(r Rename) bool {
		there, err := exists(r.To)
		return there || err != nil
	})
}

func noExt(p string) string { return fold(strings.TrimSuffix(p, filepath.Ext(p))) }

// Relabel carries out the plan as one batch that can be undone. people, if not
// nil, changes the people file in the same batch.
func Relabel(root string, plan []Rename, people PeopleEdit) (done int, err error) {
	s, err := openSession(root)
	if err != nil {
		return 0, err
	}
	defer s.close()
	if people != nil {
		if err := s.editPeople(root, people); err != nil {
			return 0, err
		}
	}
	for _, r := range plan {
		if there, err := exists(r.To); err != nil {
			return done, err
		} else if there {
			return done, fmt.Errorf("%s already exists", r.To)
		}
		// Logged first, so that a renaming cut short here can be finished.
		// Undo ignores a rename that never happened.
		if err := s.log(opRenamed, r.From, r.To, ""); err != nil {
			return done, err
		}
		if err := moveNew(r.From, r.To); err != nil {
			return done, err
		}
		done++
	}
	return done, nil
}
