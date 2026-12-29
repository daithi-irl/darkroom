package media

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"darkroom/internal/filename"
)

// Taken is the best available date for a file.
type Taken struct {
	Date      filename.Date
	Source    string // shown to the user
	Confirm   bool   // a weak guess the user must accept
	ZoneGuess bool   // converted from UTC using this computer's time zone
	Rank      int    // lower is more trustworthy
}

// PickDate applies the sources in order of trust. now and loc are normally
// time.Now() and time.Local.
func PickDate(f File, m Meta, now time.Time, loc *time.Location) Taken {
	usable := func(d filename.Date) bool {
		if d.Validate() != nil || d.Wall().After(now.Add(48*time.Hour)) {
			return false
		}
		// Clocks that were never set report the start of their calendar.
		epoch := d.Month == 1 && d.Day == 1 && (d.Year == 1904 || d.Year == 1970)
		return !epoch
	}
	if d, ok := parseMeta(m.Original); ok && usable(d) {
		return Taken{Date: d, Source: "photo metadata", Rank: 1}
	}
	if d, ok := parseMeta(m.VideoLocal); ok && usable(d) {
		return Taken{Date: d, Source: "video metadata", Rank: 2}
	}
	named, utc, ok := dateInName(f.Path)
	ok = ok && usable(named)
	if ok && named.HasTime {
		if utc {
			return Taken{Date: toLocal(named, loc), Source: "filename (converted from UTC)", ZoneGuess: true, Rank: 4}
		}
		return Taken{Date: named, Source: "filename", Rank: 3}
	}
	if d, valid := parseMeta(m.VideoUTC); valid && d.HasTime && usable(d) {
		return Taken{Date: toLocal(d, loc), Source: "video metadata (converted from UTC)", ZoneGuess: true, Rank: 5}
	}
	if ok {
		return Taken{Date: named, Source: "filename (day only)", Rank: 6}
	}
	// A month or year alone counts only in a name that is clearly the user's.
	if n, err := filename.Parse(f.Path); err == nil && usable(n.Date) && (n.Description != "" || len(n.Tags)+len(n.People) > 0) {
		return Taken{Date: n.Date, Source: "filename", Rank: 6}
	}
	if d, valid := parseMeta(m.Digitized); valid && usable(d) {
		return Taken{Date: d, Source: "date scanned or saved", Confirm: true, Rank: 7}
	}
	return Taken{Date: filename.FromWall(f.ModTime.In(loc)), Source: "file modified date", Confirm: true, Rank: 8}
}

func toLocal(d filename.Date, loc *time.Location) filename.Date {
	return filename.FromWall(d.Wall().In(loc))
}

var metaRE = regexp.MustCompile(`^(\d{4})(?:[:-](\d{2})(?:[:-](\d{2})(?:[ T](\d{2}):(\d{2})(?::(\d{2}))?)?)?)?`)

// parseMeta reads the local part of an embedded date, which may be partial.
func parseMeta(s string) (filename.Date, bool) {
	m := metaRE.FindStringSubmatch(s)
	if m == nil {
		return filename.Date{}, false
	}
	if m[2] == "00" || m[3] == "00" {
		return filename.Date{}, false
	}
	return build(m[1:])
}

func build(parts []string) (filename.Date, bool) {
	var n [6]int
	for i, p := range parts {
		n[i], _ = strconv.Atoi(p)
	}
	d := filename.Date{Year: n[0], Month: n[1], Day: n[2], HasTime: parts[3] != "", Hour: n[3], Minute: n[4], Second: n[5]}
	return d, d.Validate() == nil
}

// Matches IMG_20140312_143205, IMG-20140312-WA0001, 2014-03-12 14.32.05 and
// "Screenshot 2025-12-12 at 2.32.05 PM", but not a date inside a longer number.
var nameRE = regexp.MustCompile(`(?i)(?:^|\D)((?:19|20)\d{2})[-_.]?(\d{2})[-_.]?(\d{2})(?:(?:[-_. T]| at )(\d{1,2})[-_.:]?(\d{2})[-_.:]?(\d{2})(?:\d{3})?(?:\D|$)(?:([ap])m)?|\D|$)`)

func dateInName(path string) (d filename.Date, utc, ok bool) {
	base := filepath.Base(path)
	base = strings.TrimSuffix(base, filepath.Ext(base))
	base = strings.NewReplacer("\u202f", " ", "\u00a0", " ").Replace(base)
	m := nameRE.FindStringSubmatch(base)
	if m == nil {
		return d, false, false
	}
	d, ok = build(m[1:7])
	if !ok { // the digits after the date were not a time
		d, ok = build([]string{m[1], m[2], m[3], "", "", ""})
	}
	if d.HasTime && m[7] != "" && d.Hour >= 1 && d.Hour <= 12 {
		d.Hour %= 12
		if strings.EqualFold(m[7], "p") {
			d.Hour += 12
		}
	}
	// Google Pixel phones name files in UTC.
	return d, strings.HasPrefix(strings.ToUpper(base), "PXL_"), ok
}
