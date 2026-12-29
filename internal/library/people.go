package library

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"darkroom/internal/filename"
)

// PeopleFile says what else people are called, how they are related to the user
// and what tags they have, one per line:
//
//	june (junebug, jb-92): sister, family -- hiker, dublin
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

// Aliases maps each person in the people file to their other names, such as
// online handles. Photos carry only the person's own name.
type Aliases map[string][]string

// Owners returns the people with an alias. There is only one, unless the file
// was edited by hand.
func (a Aliases) Owners(alias string) []string { return Relations(a).Who(alias) }

// All returns every alias in use.
func (a Aliases) All() []string { return Relations(a).All() }

// Person returns who a name stands for, which is itself unless it is an alias
// of just one person.
func (a Aliases) Person(name string) string {
	if _, ok := a[name]; ok {
		return name
	}
	if who := a.Owners(name); len(who) == 1 {
		return who[0]
	}
	return name
}

// Names returns everything that the person or people with a name are called.
func (a Aliases) Names(name string) []string {
	out := union([]string{name}, a.Owners(name))
	for _, p := range slices.Clone(out) {
		out = union(out, a[p])
	}
	return out
}

// PeopleFacts is what the people file says. Everyone in it is in all the maps.
type PeopleFacts struct {
	Relations Relations
	Aliases   Aliases
	Tags      Relations // from the same set as the tags on photos
	Problems  []string  // the lines that make no sense
}

// facts is what the file says about one person.
type facts struct{ aliases, rels, tags []string }

func (p PeopleFacts) of(person string) facts {
	return facts{p.Aliases[person], p.Relations[person], p.Tags[person]}
}

// TagsOf returns the tags of a person, whichever of their names is given.
func (p PeopleFacts) TagsOf(person string) []string {
	var out []string
	for _, name := range p.Aliases.Names(person) {
		out = union(out, p.Tags[name])
	}
	return out
}

// LoadPeople reads the people file, which need not exist.
func LoadPeople(root string) (PeopleFacts, error) {
	text, err := readPeople(root)
	if err != nil {
		return PeopleFacts{}, err
	}
	return parsePeople(text), nil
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

func parsePeople(text string) PeopleFacts {
	out := PeopleFacts{Relations: Relations{}, Aliases: Aliases{}, Tags: Relations{}}
	n := 0
	for line := range strings.Lines(text) {
		n++
		person, f, err := parsePerson(line)
		if err != nil {
			out.Problems = append(out.Problems, fmt.Sprintf("%s line %d: %v", PeopleFile, n, err))
		} else if person != "" {
			out.Relations[person] = union(out.Relations[person], f.rels)
			out.Aliases[person] = union(out.Aliases[person], f.aliases)
			out.Tags[person] = union(out.Tags[person], f.tags)
		}
	}
	return out
}

// parsePerson reads one line. person is "" for a blank line or a # comment.
func parsePerson(line string) (person string, f facts, err error) {
	line = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
	if line == "" || strings.HasPrefix(line, "#") {
		return "", f, nil
	}
	// As in filenames, tags follow a double hyphen, which no cleaned word has.
	if m := personTagsRE.FindStringSubmatchIndex(line); m != nil {
		if f.tags, err = CleanPersonTags(strings.Split(line[m[1]:], ",")); err != nil {
			return "", f, err
		}
		line = line[:m[0]]
	}
	name, rest, _ := strings.Cut(line, ":")
	// The space matters: june-(work) is a possible name.
	if before, in, ok := strings.Cut(strings.TrimSpace(name), " ("); ok && strings.HasSuffix(in, ")") {
		name = before
		if f.aliases, err = CleanAliases(strings.Split(strings.TrimSuffix(in, ")"), ",")); err != nil {
			return "", f, err
		}
	}
	if person, err = filename.CleanWord("person", name); err != nil {
		return "", f, err
	}
	f.rels, err = CleanRelations(rest)
	return person, f, err
}

var personTagsRE = regexp.MustCompile(`\s--(\s|$)`)

// CleanPersonTags puts a person's tags in the form that photos' tags take.
func CleanPersonTags(raw []string) ([]string, error) { return cleanEach("tag", raw) }

// CleanAliases puts aliases in the form that names take.
func CleanAliases(raw []string) ([]string, error) {
	var out []string
	for _, w := range raw {
		if strings.TrimSpace(w) == "" {
			continue
		}
		// Brackets surround the aliases in the file.
		w, err := filename.CleanWord("alias", strings.NewReplacer("(", " ", ")", " ").Replace(w))
		if err != nil {
			return nil, err
		}
		out = union(out, []string{w})
	}
	return out, nil
}

// CleanRelations reads relationships separated by commas.
func CleanRelations(s string) ([]string, error) {
	return cleanEach("relationship", strings.Split(s, ","))
}

func cleanEach(kind string, raw []string) ([]string, error) {
	var out []string
	for _, w := range raw {
		if strings.TrimSpace(w) == "" {
			continue
		}
		w, err := filename.CleanWord(kind, w)
		if err != nil {
			return nil, err
		}
		out = union(out, []string{w})
	}
	return out, nil
}

// SplitPeople separates people typed with relationships, such as
// "june: sister family", from their relationships. An alias becomes the person
// it stands for.
func SplitPeople(typed []string, a Aliases) (people []string, r Relations, err error) {
	r = Relations{}
	for _, s := range typed {
		name, rest, _ := strings.Cut(s, ":")
		person, err := filename.CleanWord("person", name)
		if err != nil {
			return nil, nil, err
		}
		person = a.Person(person)
		people = union(people, []string{person})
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
	return editPerson(person, func(f *facts) { f.rels = rels })
}

// SetAliases replaces a person's aliases.
func SetAliases(person string, aliases []string) PeopleEdit {
	return editPerson(person, func(f *facts) { f.aliases = aliases })
}

// SetPersonTags replaces a person's tags.
func SetPersonTags(person string, tags []string) PeopleEdit {
	return editPerson(person, func(f *facts) { f.tags = tags })
}

// ReplaceTag renames a tag on everyone who has it, or with to "" removes it.
func ReplaceTag(from, to string) PeopleEdit {
	return func(text string) string {
		all := parsePeople(text)
		for _, person := range all.Tags.Who(from) {
			var tags []string
			for _, t := range all.Tags[person] {
				if t == from {
					t = to
				}
				if t != "" {
					tags = union(tags, []string{t})
				}
			}
			text = SetPersonTags(person, tags)(text)
		}
		return text
	}
}

// editPerson changes part of what is said about a person.
func editPerson(person string, change func(*facts)) PeopleEdit {
	return func(text string) string {
		f := parsePeople(text).of(person)
		change(&f)
		return rewrite(text, person, "", f)
	}
}

// AddRelations adds to what is said about each person. It is nil if there is
// nothing to add.
func AddRelations(add Relations) PeopleEdit {
	if len(add) == 0 {
		return nil
	}
	return func(text string) string {
		have := parsePeople(text)
		for _, person := range slices.Sorted(maps.Keys(add)) {
			// Leave the line as it was typed if it says all this already.
			if all := union(slices.Clone(have.Relations[person]), add[person]); len(all) > len(have.Relations[person]) {
				text = SetRelations(person, all)(text)
			}
		}
		return text
	}
}

// MovePerson gives a person's relationships, aliases and tags to another, as
// well as any that one has already. With to "" they are dropped.
func MovePerson(from, to string) PeopleEdit {
	return func(text string) string {
		all := parsePeople(text)
		if _, ok := all.Relations[from]; !ok {
			return text
		}
		if to == "" {
			return rewrite(text, from, "", facts{})
		}
		a, b := all.of(to), all.of(from)
		return rewrite(text, to, from, facts{
			aliases: slices.DeleteFunc(union(a.aliases, b.aliases), func(s string) bool { return s == to }),
			rels:    union(a.rels, b.rels),
			tags:    union(a.tags, b.tags),
		})
	}
}

// rewrite gives a person one line in place of any they had, and drops the
// lines of the person called gone. With nothing to say the line goes too.
// Every other line, such as a comment, is kept as it is.
func rewrite(text, person, gone string, f facts) string {
	entry := ""
	if len(f.aliases)+len(f.rels)+len(f.tags) > 0 {
		entry = person
		if len(f.aliases) > 0 {
			entry += " (" + strings.Join(f.aliases, ", ") + ")"
		}
		if len(f.rels) > 0 {
			entry += ": " + strings.Join(f.rels, ", ")
		}
		if len(f.tags) > 0 {
			entry += " -- " + strings.Join(f.tags, ", ")
		}
		entry += "\n"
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
