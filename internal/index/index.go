// Package index searches the library. The filenames are the real record and are
// read on every search. The index file only remembers what ExifTool found inside
// each photo, which is slow to read; it can be deleted at any time.
package index

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"darkroom/internal/filename"
	"darkroom/internal/library"
	"darkroom/internal/media"
	"darkroom/internal/place"
)

// version changes whenever the file format does, which triggers a rebuild.
const version = 1

// saved is the index file.
type saved struct {
	Version int              `json:"version"`
	Photos  map[string]photo `json:"photos"` // by path within the library
}

// photo is what the filename cannot tell us. Size and Modified show whether
// the file has changed since.
type photo struct {
	Size     int64   `json:"size"`
	Modified int64   `json:"modified"`
	Camera   string  `json:"camera,omitempty"`
	HasGPS   bool    `json:"gps,omitempty"`
	Lat      float64 `json:"lat,omitempty"`
	Lon      float64 `json:"lon,omitempty"`
}

// entry is one photo, ready to be searched.
type entry struct {
	Hit
	rel         string
	name        filename.Name
	kind        media.Kind
	first, last string
	words       []string
}

// Index is a searchable list of the library's photos.
type Index struct {
	entries []entry  // oldest first
	Foreign []string // library files whose names do not follow the format
}

func file(root string) string { return filepath.Join(root, library.StateDir, "index.json") }

// Open lists the library, reading inside only the files that are new or have
// changed since the last time.
func Open(root string, readMeta func([]string) (map[string]media.Meta, error)) (*Index, error) {
	l, err := media.Walk(root)
	if err != nil {
		return nil, err
	}
	var old saved
	data, err := os.ReadFile(file(root))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if json.Unmarshal(data, &old) != nil || old.Version != version { // missing, damaged, or from another version
		old = saved{}
	}

	x := &Index{}
	now := saved{version, map[string]photo{}}
	var fresh []string
	for _, f := range l.Files {
		n, err := filename.Parse(f.Path)
		if err != nil {
			x.Foreign = append(x.Foreign, f.Path)
			continue
		}
		rel, err := filepath.Rel(root, f.Path)
		if err != nil {
			return nil, err
		}
		p, ok := old.Photos[rel]
		if !ok || p.Size != f.Size || p.Modified != f.ModTime.UnixNano() {
			p = photo{Size: f.Size, Modified: f.ModTime.UnixNano()}
			fresh = append(fresh, f.Path)
		}
		now.Photos[rel] = p
		e := entry{Hit: Hit{Path: f.Path, Album: library.AlbumOf(f.Path)}, rel: rel, name: n, kind: f.Kind}
		e.first, e.last = span(n.Date)
		x.entries = append(x.entries, e)
	}
	if len(fresh) > 0 {
		metas, err := readMeta(fresh)
		if err != nil {
			return nil, fmt.Errorf("update the search index: %w", err)
		}
		for _, path := range fresh {
			rel, _ := filepath.Rel(root, path)
			p, m := now.Photos[rel], metas[path]
			p.Camera, p.HasGPS, p.Lat, p.Lon = m.Camera, m.HasGPS, m.Lat, m.Lon
			now.Photos[rel] = p
		}
	}
	if len(fresh) > 0 || len(now.Photos) != len(old.Photos) {
		if err := save(root, now); err != nil {
			return nil, fmt.Errorf("update the search index: %w", err)
		}
	}
	for i := range x.entries {
		e := &x.entries[i]
		p := now.Photos[e.rel]
		e.Camera, e.HasGPS, e.Lat, e.Lon = p.Camera, p.HasGPS, p.Lat, p.Lon
		e.words = words(strings.Join(slices.Concat([]string{e.name.Description, e.Album, e.Camera}, e.name.Tags, e.name.People), " "))
	}
	slices.SortFunc(x.entries, func(a, b entry) int {
		return cmp.Or(cmp.Compare(a.first, b.first), cmp.Compare(a.rel, b.rel))
	})
	return x, nil
}

// save replaces the index file in one step, so that a search in another window
// never sees half of it.
func save(root string, s saved) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	dir := filepath.Dir(file(root))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".index-*")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(f.Name(), file(root))
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// Remove deletes the index file, so the next Open rebuilds it.
func Remove(root string) error {
	if err := os.Remove(file(root)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// words splits text for searching, ignoring case, accents and punctuation.
func words(s string) []string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsMark(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(s))
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

// span returns the first and last moment a possibly partial date covers, in a
// form that sorts correctly.
func span(d filename.Date) (first, last string) {
	first = d.Wall().Format("2006-01-02 15:04:05")
	end := d.Wall()
	switch {
	case d.HasTime:
		return first, first
	case d.Day > 0:
		end = end.AddDate(0, 0, 1)
	case d.Month > 0:
		end = end.AddDate(0, 1, 0)
	default:
		end = end.AddDate(1, 0, 0)
	}
	return first, end.Add(-1e9).Format("2006-01-02 15:04:05")
}

// Query says what to look for; every part that is set must match.
type Query struct {
	Text         string // words, or beginnings of words, from any detail
	Tags, People []string
	Related      [][]string                   // from each list, at least one of these people
	Names        func(person string) []string // all they are called; nil for just that
	TagsOf       func(person string) []string // a person's tags count as the photo's; may be nil
	Album        string
	From, To     *filename.Date
	Kind         media.Kind // Other means any
	Near         *place.Place
	WithinKm     float64
	Limit        int
}

// Hit is one result.
type Hit struct {
	Path   string // absolute
	Album  string
	Camera string
	HasGPS bool
	Lat    float64
	Lon    float64
	Km     float64 // from Near
}

// Search returns matches, oldest first, and how many there are in total.
func (x *Index) Search(q Query) ([]Hit, int, error) {
	text := words(q.Text)
	if len(text) == 0 && strings.TrimSpace(q.Text) != "" {
		return nil, 0, fmt.Errorf("nothing to search for in %q", q.Text)
	}
	clean := func(kind string, raw []string) ([]string, error) {
		var out []string
		for _, r := range raw {
			w, err := filename.CleanWord(kind, r)
			if err != nil {
				return nil, err
			}
			out = append(out, w)
		}
		return out, nil
	}
	tags, err := clean("tag", q.Tags)
	if err != nil {
		return nil, 0, err
	}
	people, err := clean("person", q.People)
	if err != nil {
		return nil, 0, err
	}
	var album string
	if q.Album != "" {
		if album, err = filename.CleanWord("album", q.Album); err != nil {
			return nil, 0, err
		}
	}
	var from, to string
	if q.From != nil {
		from, _ = span(*q.From)
	}
	if q.To != nil {
		_, to = span(*q.To)
	}
	names := q.Names
	if names == nil {
		names = func(p string) []string { return []string{p} }
	}
	// Any of a person's names will do. Aliases are not on photos, unless a file
	// was renamed by hand.
	anyOf := [][]string{}
	for _, p := range people {
		anyOf = append(anyOf, names(p))
	}
	for _, who := range q.Related {
		var all []string
		for _, p := range who {
			all = append(all, names(p)...)
		}
		anyOf = append(anyOf, all)
	}
	tagsOf := q.TagsOf
	if tagsOf == nil {
		tagsOf = func(string) []string { return nil }
	}
	peopleTags, peopleWords := map[string][]string{}, map[string][]string{}
	for _, e := range x.entries {
		for _, p := range e.name.People {
			if _, ok := peopleWords[p]; !ok {
				peopleTags[p] = tagsOf(p)
				peopleWords[p] = words(strings.Join(append(names(p), peopleTags[p]...), " "))
			}
		}
	}
	tagged := func(e entry, tag string) bool {
		return slices.Contains(e.name.Tags, tag) ||
			slices.ContainsFunc(e.name.People, func(p string) bool { return slices.Contains(peopleTags[p], tag) })
	}
	var out []Hit
	total := 0
	for _, e := range x.entries {
		if slices.ContainsFunc(tags, func(t string) bool { return !tagged(e, t) }) ||
			slices.ContainsFunc(anyOf, func(any []string) bool {
				return !slices.ContainsFunc(any, func(p string) bool { return slices.Contains(e.name.People, p) })
			}) ||
			(album != "" && !strings.Contains(albumKey(e.Album), album)) ||
			(from != "" && e.last < from) || (to != "" && e.first > to) ||
			(q.Kind != media.Other && e.kind != q.Kind) ||
			slices.ContainsFunc(text, func(w string) bool {
				starts := func(have string) bool { return strings.HasPrefix(have, w) }
				return !slices.ContainsFunc(e.words, starts) &&
					!slices.ContainsFunc(e.name.People, func(p string) bool { return slices.ContainsFunc(peopleWords[p], starts) })
			}) {
			continue
		}
		h := e.Hit
		if q.Near != nil {
			if !h.HasGPS {
				continue
			}
			if h.Km = place.Distance(q.Near.Lat, q.Near.Lon, h.Lat, h.Lon); h.Km > q.WithinKm {
				continue
			}
		}
		if total++; q.Limit <= 0 || total <= q.Limit {
			out = append(out, h)
		}
	}
	return out, total, nil
}

// albumKey is an album folder's name in the form the user's words take.
func albumKey(s string) string {
	return strings.ToLower(norm.NFC.String(strings.ReplaceAll(s, " ", "-")))
}
