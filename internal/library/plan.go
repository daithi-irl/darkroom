// Package library names photos and files them, checking every copy before the
// original leaves the inbox.
package library

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"darkroom/internal/filename"
	"darkroom/internal/inbox"
)

// Details are what the user says about the photos being filed.
type Details struct {
	Description  string
	Tags, People []string
	Album        string         // "italy-trip", or "2025-12 italy-trip" to be exact
	Date         *filename.Date // replaces the detected date
	Shift        time.Duration  // corrects a camera clock that was wrong
	AcceptDates  bool           // use weak date guesses as they are
}

// Entry is one unit and where its files go.
type Entry struct {
	Unit *inbox.Unit
	Dst  []string // per item; "" when the library already has that file
}

// UncertainError lists files whose date the user must settle first.
type UncertainError struct{ Units []*inbox.Unit }

func (e *UncertainError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "photos without a reliable date: %d. Nothing was copied. Give --date, or use --accept-dates to keep these guesses:", len(e.Units))
	for i, u := range e.Units {
		if i == 10 {
			fmt.Fprintf(&b, "\n  ... and %d more", len(e.Units)-i)
			break
		}
		fmt.Fprintf(&b, "\n  %s: %s (%s)", filepath.Base(u.Items[0].Path), u.Taken.Date, u.Taken.Source)
	}
	return b.String()
}

// Plan chooses every destination without touching the disk.
func Plan(root string, units []*inbox.Unit, d Details) ([]Entry, error) {
	if d.Date != nil && d.Shift != 0 {
		return nil, errors.New("use either a new date or a shift, not both")
	}
	dates := make([]filename.Date, len(units))
	var unsure []*inbox.Unit
	for i, u := range units {
		dates[i] = u.Taken.Date
		switch {
		case d.Date != nil:
			dates[i] = *d.Date
		case inLibrary(u) != "": // it keeps the name it already has
		case u.Taken.Confirm && !d.AcceptDates:
			unsure = append(unsure, u)
		case d.Shift != 0:
			if !dates[i].HasTime {
				return nil, fmt.Errorf("%s has no time to shift; give it a date instead", filepath.Base(u.Items[0].Path))
			}
			dates[i] = filename.FromWall(dates[i].Wall().Add(d.Shift))
		}
	}
	if len(unsure) > 0 {
		return nil, &UncertainError{unsure}
	}

	n := namer{root: root, used: map[string]map[string]bool{}}
	album, err := n.album(d.Album, dates)
	if err != nil {
		return nil, err
	}
	var plan []Entry
	for i, u := range units {
		e, err := n.place(u, dates[i], album, d)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(u.Items[0].Path), err)
		}
		plan = append(plan, e)
	}
	return plan, nil
}

func inLibrary(u *inbox.Unit) string {
	for _, it := range u.Items {
		if it.InLibrary != "" {
			return it.InLibrary
		}
	}
	return ""
}

type namer struct {
	root string
	used map[string]map[string]bool // folder -> names without extension
}

func (n *namer) place(u *inbox.Unit, date filename.Date, album string, d Details) (Entry, error) {
	e := Entry{Unit: u, Dst: make([]string, len(u.Items))}

	name := filename.Name{Date: date, Description: d.Description, Tags: d.Tags, People: d.People}
	dir := album

	// If one half is already filed, the rest joins it under the same name, or
	// under the next number if a different file has that name.
	if filed := inLibrary(u); filed != "" {
		base := strings.TrimSuffix(filed, filepath.Ext(filed))
		free := true
		for i, it := range u.Items {
			if it.InLibrary != "" {
				continue
			}
			e.Dst[i] = base + strings.ToLower(filepath.Ext(it.Path))
			if _, err := os.Lstat(e.Dst[i]); !errors.Is(err, fs.ErrNotExist) {
				free = false
			}
		}
		if free {
			return e, nil
		}
		if n, err := filename.Parse(filed); err == nil {
			name, dir = n, filepath.Dir(filed)
		}
	}

	if dir == "" {
		dir = filepath.Join(n.root, fmt.Sprintf("%04d", date.Year))
		if date.Month > 0 {
			dir = filepath.Join(dir, month(date))
		}
	}
	used, err := n.names(dir)
	if err != nil {
		return Entry{}, err
	}
	for {
		var stem string
		for i, it := range u.Items {
			if it.InLibrary != "" {
				continue
			}
			name.Ext = filepath.Ext(it.Path)
			s, err := name.Format()
			if err != nil {
				return Entry{}, err
			}
			stem = strings.TrimSuffix(s, filepath.Ext(s))
			e.Dst[i] = filepath.Join(dir, s)
		}
		if !used[fold(stem)] {
			used[fold(stem)] = true
			return e, nil
		}
		name.Seq = max(name.Seq+1, 2)
	}
}

// names returns the names in use in a folder. Extensions are ignored, so that
// unrelated files never look like the two halves of a Live Photo.
func (n *namer) names(dir string) (map[string]bool, error) {
	if m := n.used[dir]; m != nil {
		return m, nil
	}
	m := map[string]bool{}
	n.used[dir] = m
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		m[fold(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())))] = true
	}
	return m, nil
}

func fold(s string) string { return strings.ToLower(norm.NFC.String(s)) }

func month(d filename.Date) string { return fmt.Sprintf("%04d-%02d", d.Year, d.Month) }

var albumRE = regexp.MustCompile(`^(\d{4})(?:-(\d{2}))? (.+)$`)

// album returns the folder for an album: an existing one with that name from
// about the same time, or else a new one dated from the earliest photo.
func (n *namer) album(name string, dates []filename.Date) (string, error) {
	if strings.TrimSpace(name) == "" || len(dates) == 0 {
		return "", nil
	}
	if m := albumRE.FindStringSubmatch(strings.TrimSpace(name)); m != nil {
		word, err := filename.CleanWord("album", m[3])
		if err != nil {
			return "", err
		}
		stamp := m[1]
		if m[2] != "" {
			stamp += "-" + m[2]
		}
		if _, err := filename.ParseDate(stamp); err != nil {
			return "", err
		}
		return filepath.Join(n.root, m[1], stamp+" "+word), nil
	}
	word, err := filename.CleanWord("album", name)
	if err != nil {
		return "", err
	}
	first := dates[0]
	for _, d := range dates {
		if d.Wall().Before(first.Wall()) {
			first = d
		}
	}
	best, bestGap := "", 2
	for y := first.Year - 1; y <= first.Year+1; y++ {
		dir := filepath.Join(n.root, fmt.Sprintf("%04d", y))
		entries, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		for _, e := range entries {
			m := albumRE.FindStringSubmatch(e.Name())
			if m == nil || !e.IsDir() || fold(m[3]) != word {
				continue
			}
			ay, _ := strconv.Atoi(m[1])
			am, _ := strconv.Atoi(m[2])
			gap := (ay-first.Year)*12 + am - first.Month
			if am == 0 || first.Month == 0 { // only the year is known
				gap = (ay - first.Year) * 12
			}
			if gap = max(gap, -gap); gap < bestGap {
				best, bestGap = filepath.Join(dir, e.Name()), gap
			}
		}
	}
	if best != "" {
		return best, nil
	}
	stamp := fmt.Sprintf("%04d", first.Year)
	if first.Month > 0 {
		stamp = month(first)
	}
	return filepath.Join(n.root, fmt.Sprintf("%04d", first.Year), stamp+" "+word), nil
}
