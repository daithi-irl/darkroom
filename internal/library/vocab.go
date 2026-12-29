package library

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"darkroom/internal/filename"
)

// Kind is a list of words the user manages.
type Kind string

const (
	Tags   Kind = "tag"
	People Kind = "person"
)

// Words returns the field a kind refers to.
func (k Kind) Words(n *filename.Name) *[]string {
	if k == People {
		return &n.People
	}
	return &n.Tags
}

// Vocabulary counts the photos using each tag, person and album. Words added
// by hand or in the people file but not used yet have a count of 0. Photos and
// people share one set of tags.
type Vocabulary struct {
	Tags, People, Albums map[string]int
	Aliases              Aliases
}

func wordFile(root string, k Kind) string {
	return filepath.Join(root, StateDir, map[Kind]string{Tags: "tags.txt", People: "people.txt"}[k])
}

// LoadVocabulary reads the filenames plus the two hand-kept text files.
func LoadVocabulary(root string) (Vocabulary, error) {
	v := Vocabulary{Tags: map[string]int{}, People: map[string]int{}, Albums: map[string]int{}}
	for k, m := range map[Kind]map[string]int{Tags: v.Tags, People: v.People} {
		words, err := readWords(root, k)
		if err != nil {
			return v, err
		}
		for _, w := range words {
			m[w] = 0
		}
	}
	known, err := LoadPeople(root)
	if err != nil {
		return v, err
	}
	v.Aliases = known.Aliases
	for _, t := range known.Tags.All() {
		v.Tags[t] = 0
	}
	for person := range known.Aliases {
		v.People[person] = 0
	}
	photos, _, err := Photos(root)
	if errors.Is(err, fs.ErrNotExist) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	seen := map[string]bool{}
	for p, n := range photos {
		if seen[noExt(p)] { // count a Live Photo once
			continue
		}
		seen[noExt(p)] = true
		for _, t := range n.Tags {
			v.Tags[t]++
		}
		for _, t := range n.People {
			v.People[t]++
		}
		if a := AlbumOf(p); a != "" {
			v.Albums[a]++
		}
	}
	return v, nil
}

// AlbumOf returns the album folder a library file is in, such as
// "2025-12 italy-trip", or "".
func AlbumOf(p string) string {
	if dir := filepath.Base(filepath.Dir(p)); albumRE.MatchString(dir) {
		return dir
	}
	return ""
}

func readWords(root string, k Kind) ([]string, error) {
	data, err := os.ReadFile(wordFile(root, k))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var out []string
	for line := range strings.Lines(string(data)) {
		if w, err := filename.CleanWord(string(k), line); err == nil {
			out = append(out, w)
		}
	}
	return out, nil
}

// EditWords adds and removes words in the hand-kept list.
func EditWords(root string, k Kind, add, remove []string) error {
	words, err := readWords(root, k)
	if err != nil {
		return err
	}
	words = slices.DeleteFunc(append(words, add...), func(w string) bool { return slices.Contains(remove, w) })
	slices.Sort(words)
	words = slices.Compact(words)
	p := wordFile(root, k)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	text := ""
	if len(words) > 0 {
		text = strings.Join(words, "\n") + "\n"
	}
	if err := os.WriteFile(p+".new", []byte(text), 0o600); err != nil {
		return err
	}
	return os.Rename(p+".new", p)
}

// ReplaceWord renames a word in the hand-kept list, if it is there. A word on
// photos is only taken off the list: its new name is read from the photos, and
// on the list it would outlive an undo.
func ReplaceWord(root string, k Kind, from, to string, onPhotos bool) error {
	words, err := readWords(root, k)
	if err != nil || !slices.Contains(words, from) {
		return err
	}
	var add []string
	if !onPhotos {
		add = []string{to}
	}
	return EditWords(root, k, add, []string{from})
}
