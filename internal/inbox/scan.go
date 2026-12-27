// Package inbox works out what is waiting: dates, exact duplicates, files that
// belong together, and likely events. It never changes anything.
package inbox

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/unicode/norm"

	"darkroom/internal/media"
)

// Item is one distinct file, with any identical copies of it.
type Item struct {
	media.File
	Meta      media.Meta
	Taken     media.Taken
	Dups      []media.File // identical files in the inbox
	InLibrary string       // identical file already in the library, if any
}

// Unit is one photo as you think of it: usually one file, but a Live Photo or
// a RAW+JPEG pair is several. The first item is the main one.
type Unit struct {
	Items []*Item
	Taken media.Taken
}

// Location returns the first known position.
func (u *Unit) Location() (lat, lon float64, ok bool) {
	for _, it := range u.Items {
		if it.Meta.HasGPS {
			return it.Meta.Lat, it.Meta.Lon, true
		}
	}
	return 0, 0, false
}

// Result describes the inbox.
type Result struct {
	media.Listing
	Units []*Unit // in date order
}

// Options configures Scan.
type Options struct {
	Inbox, Library string
	Only           []string // files or folders to look at; empty means all
	Now            time.Time
	Zone           *time.Location
	ReadMeta       func([]string) (map[string]media.Meta, error)
}

// Scan reads the inbox. Library may be empty or not exist yet.
func Scan(o Options) (*Result, error) {
	root, err := filepath.EvalSymlinks(o.Inbox)
	if err != nil {
		return nil, err
	}
	l, err := media.Walk(root)
	if err != nil {
		return nil, err
	}
	res := &Result{Listing: l}

	selected, wanted, err := choose(root, l.Files, o.Only)
	if err != nil {
		return nil, err
	}

	// Only files of equal size can be identical, so only those are hashed.
	var lib media.Listing
	if o.Library != "" {
		lib, err = media.Walk(o.Library)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	sameSize := map[int64][]media.File{}
	inLib := map[string]bool{}
	for _, f := range l.Files {
		sameSize[f.Size] = append(sameSize[f.Size], f)
	}
	for _, f := range lib.Files {
		inLib[f.Path] = true
		sameSize[f.Size] = append(sameSize[f.Size], f)
	}
	var toHash []string
	for _, fs := range sameSize {
		if len(fs) > 1 && slices.ContainsFunc(fs, func(f media.File) bool { return wanted[f.Path] }) {
			for _, f := range fs {
				toHash = append(toHash, f.Path)
			}
		}
	}
	hashes, err := hashAll(toHash)
	if err != nil {
		return nil, err
	}

	// Collect each set of identical files; a file with no twin is its own set.
	type set struct {
		files []media.File
		lib   string
	}
	sets := map[string]*set{}
	for _, fs := range sameSize {
		for _, f := range fs {
			key := hashes[f.Path]
			if key == "" {
				key = f.Path
			}
			s := sets[key]
			if s == nil {
				s = &set{}
				sets[key] = s
			}
			if inLib[f.Path] {
				if s.lib == "" || f.Path < s.lib {
					s.lib = f.Path
				}
			} else {
				s.files = append(s.files, f)
			}
		}
	}
	var read []string
	for key, s := range sets {
		if !slices.ContainsFunc(s.files, func(f media.File) bool { return wanted[f.Path] }) {
			delete(sets, key)
			continue
		}
		for _, f := range s.files {
			read = append(read, f.Path)
		}
	}
	slices.Sort(read)
	metas, err := o.ReadMeta(read)
	if err != nil {
		return nil, err
	}

	// A copy with its Live Photo or RAW partner beside it is the one to keep.
	sharing := map[string]int{}
	for _, f := range l.Files {
		sharing[stem(f.Path)]++
	}
	var items []*Item
	for _, s := range sets {
		taken := func(f media.File) media.Taken { return media.PickDate(f, metas[f.Path], o.Now, o.Zone) }
		// The copies differ only in name and modified date, so take the best
		// date any of them offers; copying a file only makes its date later.
		best := slices.MinFunc(s.files, func(a, b media.File) int {
			return cmp.Or(cmp.Compare(taken(a).Rank, taken(b).Rank), a.ModTime.Compare(b.ModTime))
		})
		slices.SortFunc(s.files, func(a, b media.File) int {
			return cmp.Or(
				prefer(selected[a.Path], selected[b.Path]),
				prefer(wanted[a.Path], wanted[b.Path]),
				prefer(sharing[stem(a.Path)] > 1, sharing[stem(b.Path)] > 1),
				cmp.Compare(taken(a).Rank, taken(b).Rank),
				cmp.Compare(a.Path, b.Path))
		})
		keep := s.files[0]
		items = append(items, &Item{File: keep, Meta: metas[keep.Path], Taken: taken(best), Dups: s.files[1:], InLibrary: s.lib})
	}
	res.Units = pair(items)
	if len(o.Only) > 0 {
		res.Units = slices.DeleteFunc(res.Units, func(u *Unit) bool {
			return !slices.ContainsFunc(u.Items, func(it *Item) bool { return selected[it.Path] })
		})
	}
	return res, nil
}

func prefer(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	}
	return 1
}

// stem identifies files that differ only in extension.
func stem(p string) string { return fold(strings.TrimSuffix(p, filepath.Ext(p))) }

func fold(p string) string { return strings.ToLower(norm.NFC.String(p)) }

// choose returns the files the user named, and those plus their possible
// partners (same folder and name, different extension).
func choose(root string, files []media.File, only []string) (selected, wanted map[string]bool, err error) {
	selected, wanted = map[string]bool{}, map[string]bool{}
	if len(only) == 0 {
		for _, f := range files {
			selected[f.Path], wanted[f.Path] = true, true
		}
		return selected, wanted, nil
	}
	stems := map[string]bool{}
	for _, arg := range only {
		abs, err := filepath.Abs(arg)
		if err != nil {
			return nil, nil, err
		}
		real, err := filepath.EvalSymlinks(abs)
		if err != nil {
			return nil, nil, err
		}
		key, found := fold(real), false
		if base := fold(root); key != base && !strings.HasPrefix(key, base+"/") {
			return nil, nil, fmt.Errorf("%s is not in the inbox (%s)", arg, root)
		}
		for _, f := range files {
			if p := fold(f.Path); p == key || strings.HasPrefix(p, key+"/") {
				selected[f.Path], found = true, true
				stems[stem(f.Path)] = true
			}
		}
		if !found {
			return nil, nil, fmt.Errorf("%s: no usable photos or videos there", arg)
		}
	}
	for _, f := range files {
		if stems[stem(f.Path)] {
			wanted[f.Path] = true
		}
	}
	return selected, wanted, nil
}

// pair joins files with the same folder and name, when their dates or Live
// Photo IDs agree. A shared name alone is not enough: cameras reuse names.
func pair(items []*Item) []*Unit {
	slices.SortFunc(items, func(a, b *Item) int {
		return cmp.Or(
			cmp.Compare(stem(a.Path), stem(b.Path)),
			cmp.Compare(a.Kind, b.Kind), // photos before videos
			cmp.Compare(a.Taken.Rank, b.Taken.Rank),
			cmp.Compare(a.Path, b.Path))
	})
	var units []*Unit
	var name string
	first := 0 // units[first:] share the current name
	for _, it := range items {
		if s := stem(it.Path); s != name {
			name, first = s, len(units)
		}
		joined := false
		for _, u := range units[first:] {
			clash := slices.ContainsFunc(u.Items, func(o *Item) bool {
				return strings.EqualFold(filepath.Ext(o.Path), filepath.Ext(it.Path))
			})
			if !clash && together(u.Items[0], it) {
				u.Items = append(u.Items, it)
				joined = true
				break
			}
		}
		if !joined {
			units = append(units, &Unit{Items: []*Item{it}})
		}
	}
	for _, u := range units {
		u.Taken = slices.MinFunc(u.Items, func(a, b *Item) int { return cmp.Compare(a.Taken.Rank, b.Taken.Rank) }).Taken
	}
	slices.SortStableFunc(units, func(a, b *Unit) int {
		return a.Taken.Date.Wall().Compare(b.Taken.Date.Wall())
	})
	return units
}

func together(a, b *Item) bool {
	if a.Meta.ContentID != "" && b.Meta.ContentID != "" {
		return a.Meta.ContentID == b.Meta.ContentID
	}
	if a.Taken.Confirm || b.Taken.Confirm || !a.Taken.Date.HasTime || !b.Taken.Date.HasTime {
		return false
	}
	gap := a.Taken.Date.Wall().Sub(b.Taken.Date.Wall()).Abs()
	if a.Taken.ZoneGuess != b.Taken.ZoneGuess && gap < 15*time.Hour {
		// One side may be in the wrong time zone; zones differ by quarter hours.
		gap %= 15 * time.Minute
		gap = min(gap, 15*time.Minute-gap)
	}
	return gap <= 10*time.Second
}

// hashAll returns the SHA-256 of each file.
func hashAll(paths []string) (map[string]string, error) {
	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		errs []error
		out  = map[string]string{}
		slot = make(chan struct{}, 4)
	)
	for _, p := range paths {
		wg.Add(1)
		slot <- struct{}{}
		go func() {
			defer func() { <-slot; wg.Done() }()
			sum, err := HashFile(p)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			out[p] = sum
		}()
	}
	wg.Wait()
	return out, errors.Join(errs...)
}

// HashFile returns a file's SHA-256 in hex.
func HashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("%s: %w", p, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
