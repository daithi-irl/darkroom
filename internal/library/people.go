package library

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"darkroom/internal/filename"
)

// PeopleFile says how people are related to the user, one per line:
//
//	june: sister, family
//
// Photos cannot tell us this, so the file sits in plain sight at the top of
// the library, where it is copied along with the photos and edited by hand.
const PeopleFile = "people.txt"

// maxPeopleFile keeps a change to the file within one line of the journal.
const maxPeopleFile = 64 << 10

// ErrPeopleEdited means that Undo left the people file as it was.
var ErrPeopleEdited = errors.New("undone, except that " + PeopleFile + " has been changed since, so it was left alone")

// Relations maps each person in the people file to their relationships.
type Relations map[string][]string

// Who returns the people with a relationship.
func (r Relations) Who(relation string) []string {
	var out []string
	for person, rels := range r {
		if slices.Contains(rels, relation) {
			out = append(out, person)
		}
	}
	slices.Sort(out)
	return out
}

// All returns every relationship in use.
func (r Relations) All() []string {
	var out []string
	for _, rels := range r {
		out = append(out, rels...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// LoadRelations reads the people file, which need not exist. problems lists
// the lines that make no sense.
func LoadRelations(root string) (r Relations, problems []string, err error) {
	text, err := readPeople(root)
	if err != nil {
		return nil, nil, err
	}
	r, problems = parsePeople(text)
	return r, problems, nil
}

func readPeople(root string) (string, error) {
	p := filepath.Join(root, PeopleFile)
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !utf8.Valid(data) {
		return "", fmt.Errorf("%s is not plain UTF-8 text; save it again as that", p)
	}
	if len(data) > maxPeopleFile {
		return "", fmt.Errorf("%s is larger than %d KB", p, maxPeopleFile>>10)
	}
	return string(data), nil
}

func parsePeople(text string) (Relations, []string) {
	r := Relations{}
	var problems []string
	n := 0
	for line := range strings.Lines(text) {
		n++
		person, rels, err := parsePerson(line)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s line %d: %v", PeopleFile, n, err))
		} else if person != "" {
			r[person] = union(r[person], rels)
		}
	}
	return r, problems
}

// parsePerson reads one line. person is "" for a blank line or a # comment.
func parsePerson(line string) (person string, rels []string, err error) {
	line = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
	if line == "" || strings.HasPrefix(line, "#") {
		return "", nil, nil
	}
	name, rest, _ := strings.Cut(line, ":")
	if person, err = filename.CleanWord("person", name); err != nil {
		return "", nil, err
	}
	rels, err = CleanRelations(rest)
	return person, rels, err
}

// CleanRelations reads relationships separated by commas.
func CleanRelations(s string) ([]string, error) {
	var out []string
	for _, w := range strings.Split(s, ",") {
		if strings.TrimSpace(w) == "" {
			continue
		}
		w, err := filename.CleanWord("relationship", w)
		if err != nil {
			return nil, err
		}
		out = union(out, []string{w})
	}
	return out, nil
}

// SplitPeople separates people typed with relationships, such as
// "june: sister family", from their relationships.
func SplitPeople(typed []string) (people []string, r Relations, err error) {
	r = Relations{}
	for _, s := range typed {
		name, rest, _ := strings.Cut(s, ":")
		person, err := filename.CleanWord("person", name)
		if err != nil {
			return nil, nil, err
		}
		people = append(people, person)
		rels, err := CleanRelations(strings.Join(strings.Fields(rest), ","))
		if err != nil {
			return nil, nil, err
		}
		if len(rels) > 0 {
			r[person] = union(r[person], rels)
		}
	}
	return people, r, nil
}

// union adds the words that are new, keeping the order the user chose.
func union(a, b []string) []string {
	for _, w := range b {
		if !slices.Contains(a, w) {
			a = append(a, w)
		}
	}
	return a
}

// PeopleEdit changes the text of the people file.
type PeopleEdit func(text string) string

// SetRelations replaces what is said about a person.
func SetRelations(person string, rels []string) PeopleEdit {
	return func(text string) string { return rewrite(text, person, "", rels) }
}

// AddRelations adds to what is said about each person. It is nil if there is
// nothing to add.
func AddRelations(add Relations) PeopleEdit {
	if len(add) == 0 {
		return nil
	}
	return func(text string) string {
		have, _ := parsePeople(text)
		for _, person := range slices.Sorted(maps.Keys(add)) {
			// Leave the line as it was typed if it says all this already.
			if all := union(slices.Clone(have[person]), add[person]); len(all) > len(have[person]) {
				text = rewrite(text, person, "", all)
			}
		}
		return text
	}
}

// MovePerson gives a person's relationships to another, as well as any that
// one has already. With to "" they are dropped.
func MovePerson(from, to string) PeopleEdit {
	return func(text string) string {
		r, _ := parsePeople(text)
		if _, ok := r[from]; !ok {
			return text
		}
		if to == "" {
			return rewrite(text, from, "", nil)
		}
		return rewrite(text, to, from, union(r[to], r[from]))
	}
}

// rewrite gives a person one line in place of any they had, and drops the
// lines of the person called gone. With no relationships the line goes too.
// Every other line, such as a comment, is kept as it is.
func rewrite(text, person, gone string, rels []string) string {
	entry := ""
	if len(rels) > 0 {
		entry = person + ": " + strings.Join(rels, ", ") + "\n"
	}
	var b strings.Builder
	for line := range strings.Lines(text) {
		if p, _, err := parsePerson(line); err == nil && p != "" && (p == person || p == gone) {
			b.WriteString(entry)
			entry = ""
			continue
		}
		b.WriteString(line)
	}
	if entry != "" {
		if s := b.String(); s != "" && !strings.HasSuffix(s, "\n") {
			b.WriteString("\n")
		}
		b.WriteString(entry)
	}
	return b.String()
}

// EditPeople changes the people file as a batch that can be undone.
func EditPeople(root string, edit PeopleEdit) error {
	_, err := Relabel(root, nil, edit)
	return err
}

func (s *session) editPeople(root string, edit PeopleEdit) error {
	old, err := readPeople(root)
	if err != nil {
		return err
	}
	text := edit(old)
	if text == old {
		return nil
	}
	if len(text) > maxPeopleFile {
		return fmt.Errorf("%s would be larger than %d KB", PeopleFile, maxPeopleFile>>10)
	}
	// Logged first: Undo ignores a change that never happened.
	if err := s.log(opPeople, old, text, ""); err != nil {
		return err
	}
	return s.writePeople(root, text)
}

// writePeople replaces the file in one step. No text means no file.
func (s *session) writePeople(root, text string) error {
	p := filepath.Join(root, PeopleFile)
	if real, err := filepath.EvalSymlinks(p); err == nil {
		p = real
	}
	if text == "" {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	mode := fs.FileMode(0o600)
	if info, err := os.Stat(p); err == nil {
		mode = info.Mode().Perm()
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".people-*")
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	if err = errors.Join(err, f.Chmod(mode), f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), p)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// restorePeople undoes a change, unless the file was edited after it.
func (s *session) restorePeople(root string, r Record) error {
	now, err := readPeople(root)
	if err != nil {
		return err
	}
	switch now {
	case r.From: // never changed, or already restored
		return nil
	case r.To:
		return s.writePeople(root, r.From)
	}
	return ErrPeopleEdited
}
