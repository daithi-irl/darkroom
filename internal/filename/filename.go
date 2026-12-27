// Package filename converts between photo details and names such as
//
//	2025-12-12_143205 pompeii graffiti -- historical new-york @june.heic
//
// The name is the permanent record, so anything Format writes, Parse reads
// back unchanged, and details that do not fit are an error, never dropped.
package filename

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// MaxBytes is the longest name that macOS and Linux both accept.
const MaxBytes = 255

// ErrFormat means that a name does not follow the format.
var ErrFormat = errors.New("not in the photo name format")

// TooLongError says how much must be cut before a name fits.
type TooLongError struct{ Over int }

func (e *TooLongError) Error() string {
	return fmt.Sprintf("name is %d bytes over the %d-byte limit; shorten the description or remove a tag", e.Over, MaxBytes)
}

// Date is a possibly partial local date. Month and Day are 0 when unknown.
type Date struct {
	Year, Month, Day     int
	HasTime              bool
	Hour, Minute, Second int
}

// Name holds the details stored in a filename.
type Name struct {
	Date        Date
	Seq         int // 2 or more tells apart photos with otherwise equal names
	Description string
	Tags        []string
	People      []string // without the leading @
	Ext         string   // without the leading dot
}

var stampRE = regexp.MustCompile(`^(\d{4})(?:-(\d{2})(?:-(\d{2})(?:_(\d{2})(\d{2})(\d{2}))?)?)?(?:-(\d+))?$`)

// ParseDate reads 1998, 1998-07, 1998-07-04 or 1998-07-04_143205.
func ParseDate(s string) (Date, error) {
	d, seq, err := parseStamp(s)
	if err == nil && seq != 0 {
		err = fmt.Errorf("%w: bad date %q", ErrFormat, s)
	}
	return d, err
}

func (d Date) String() string {
	s := fmt.Sprintf("%04d", d.Year)
	if d.Month > 0 {
		s += fmt.Sprintf("-%02d", d.Month)
	}
	if d.Day > 0 {
		s += fmt.Sprintf("-%02d", d.Day)
	}
	if d.HasTime {
		s += fmt.Sprintf("_%02d%02d%02d", d.Hour, d.Minute, d.Second)
	}
	return s
}

// Validate reports dates that do not exist, such as 30 February.
func (d Date) Validate() error { return d.validate() }

// Wall returns the date as a clock reading, using UTC only as a container.
// Unknown parts become their earliest value.
func (d Date) Wall() time.Time {
	return time.Date(d.Year, time.Month(max(d.Month, 1)), max(d.Day, 1), d.Hour, d.Minute, d.Second, 0, time.UTC)
}

// FromWall is the reverse of Wall for a full date and time.
func FromWall(t time.Time) Date {
	return Date{Year: t.Year(), Month: int(t.Month()), Day: t.Day(), HasTime: true, Hour: t.Hour(), Minute: t.Minute(), Second: t.Second()}
}

func (d Date) validate() error {
	bad := fmt.Errorf("invalid date %s", d)
	if d.Year < 1800 || d.Year > 9999 || (d.Day != 0 && d.Month == 0) || (d.HasTime && d.Day == 0) {
		return bad
	}
	if !d.HasTime && (d.Hour != 0 || d.Minute != 0 || d.Second != 0) {
		return bad
	}
	// time.Date rolls over values such as 30 February, so compare.
	m, day := max(d.Month, 1), max(d.Day, 1)
	if d.Month < 0 || d.Day < 0 {
		return bad
	}
	t := time.Date(d.Year, time.Month(m), day, d.Hour, d.Minute, d.Second, 0, time.UTC)
	if t.Year() != d.Year || int(t.Month()) != m || t.Day() != day ||
		t.Hour() != d.Hour || t.Minute() != d.Minute || t.Second() != d.Second {
		return bad
	}
	return nil
}

func parseStamp(s string) (Date, int, error) {
	m := stampRE.FindStringSubmatch(s)
	if m == nil {
		return Date{}, 0, fmt.Errorf("%w: %q is not a date", ErrFormat, s)
	}
	var n [8]int
	for i := 1; i < len(m); i++ {
		if m[i] == "" {
			continue
		}
		v, err := strconv.Atoi(m[i])
		if err != nil {
			return Date{}, 0, fmt.Errorf("%w: %q: number too large", ErrFormat, s)
		}
		n[i-1] = v
	}
	// A two-digit 00 would otherwise look like "unknown".
	if (m[2] != "" && n[1] == 0) || (m[3] != "" && n[2] == 0) || (m[7] != "" && n[6] < 2) {
		return Date{}, 0, fmt.Errorf("%w: bad date %q", ErrFormat, s)
	}
	d := Date{Year: n[0], Month: n[1], Day: n[2], HasTime: m[4] != "", Hour: n[3], Minute: n[4], Second: n[5]}
	if err := d.validate(); err != nil {
		return Date{}, 0, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	return d, n[6], nil
}

// Normalize returns the details as they will be stored: lowercase, with
// unsafe characters removed and tags sorted. It fails if a value would
// disappear entirely.
func (n Name) Normalize() (Name, error) {
	if err := n.Date.validate(); err != nil {
		return Name{}, err
	}
	if n.Seq != 0 && n.Seq < 2 {
		return Name{}, fmt.Errorf("invalid sequence number %d", n.Seq)
	}
	out := Name{Date: n.Date, Seq: n.Seq, Description: cleanDescription(n.Description)}
	if out.Description == "" && strings.TrimSpace(n.Description) != "" {
		return Name{}, fmt.Errorf("description %q has no usable characters", n.Description)
	}
	var err error
	if out.Tags, err = cleanWords("tag", n.Tags); err != nil {
		return Name{}, err
	}
	if out.People, err = cleanWords("person", n.People); err != nil {
		return Name{}, err
	}
	out.Ext = strings.ToLower(strings.TrimPrefix(n.Ext, "."))
	if !extRE.MatchString(out.Ext) {
		return Name{}, fmt.Errorf("invalid file extension %q", n.Ext)
	}
	return out, nil
}

var extRE = regexp.MustCompile(`^[a-z0-9]+$`)

// Format normalizes the details and returns the filename.
func (n Name) Format() (string, error) {
	n, err := n.Normalize()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(n.Date.String())
	if n.Seq > 0 {
		if n.Date.Day == 0 {
			// Three digits, so that 1998-012 cannot be read as December.
			fmt.Fprintf(&b, "-%03d", n.Seq)
		} else {
			fmt.Fprintf(&b, "-%d", n.Seq)
		}
	}
	if n.Description != "" {
		b.WriteString(" " + n.Description)
	}
	if len(n.Tags)+len(n.People) > 0 {
		b.WriteString(" --")
		for _, t := range n.Tags {
			b.WriteString(" " + t)
		}
		for _, p := range n.People {
			b.WriteString(" @" + p)
		}
	}
	b.WriteString("." + n.Ext)
	if over := b.Len() - MaxBytes; over > 0 {
		return "", &TooLongError{Over: over}
	}
	return b.String(), nil
}

// Parse reads a filename or path. Hand-edited names are accepted if their
// structure is right; the result is always normalized.
func Parse(path string) (Name, error) {
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	if ext == "" {
		return Name{}, fmt.Errorf("%w: no file extension", ErrFormat)
	}
	stamp, rest, _ := strings.Cut(strings.TrimSuffix(base, ext), " ")
	date, seq, err := parseStamp(stamp)
	if err != nil {
		return Name{}, err
	}
	n := Name{Date: date, Seq: seq, Ext: ext}
	rest = " " + rest + " "
	if i := strings.LastIndex(rest, " -- "); i >= 0 {
		for _, w := range strings.Fields(rest[i+4:]) {
			if p, ok := strings.CutPrefix(w, "@"); ok {
				n.People = append(n.People, p)
			} else {
				n.Tags = append(n.Tags, w)
			}
		}
		rest = rest[:i]
	}
	n.Description = rest
	n, err = n.Normalize()
	if err != nil {
		return Name{}, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	return n, nil
}

var hyphens = regexp.MustCompile(`-{2,}`)

func cleanDescription(s string) string {
	s = strings.Join(strings.Fields(clean(s)), " ")
	s = hyphens.ReplaceAllString(s, "-")
	return strings.Trim(s, " -")
}

// CleanWord returns one tag-style word, as used for album folders.
func CleanWord(kind, s string) (string, error) {
	w, err := cleanWords(kind, []string{s})
	if err != nil {
		return "", err
	}
	return w[0], nil
}

// cleanWords turns each value into one hyphenated word, sorted and unique.
func cleanWords(kind string, in []string) ([]string, error) {
	var out []string
	for _, raw := range in {
		s := strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) || r == '_' || r == ',' || r == '@' {
				return '-'
			}
			return r
		}, clean(raw))
		s = strings.Trim(hyphens.ReplaceAllString(s, "-"), "-")
		if s == "" {
			return nil, fmt.Errorf("%s %q has no usable characters", kind, raw)
		}
		out = append(out, s)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// clean lowercases text and replaces characters that macOS, Linux or Windows
// reject. NFC makes an accented letter the same bytes however it was typed.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == unicode.ReplacementChar || unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r):
			return ' '
		case unicode.Is(unicode.Cf, r): // invisible formatting
			return -1
		}
		return unicode.ToLower(r)
	}, strings.ToValidUTF8(s, " "))
	return norm.NFC.String(s)
}

// Human returns the date for display, such as 2 Jan 2006 15:04.
func Human(d Date) string {
	switch {
	case d.HasTime:
		return d.Wall().Format("2 Jan 2006 15:04")
	case d.Day > 0:
		return d.Wall().Format("2 Jan 2006")
	case d.Month > 0:
		return d.Wall().Format("Jan 2006")
	}
	return d.Wall().Format("2006")
}

// HumanRange returns a date range for display.
func HumanRange(a, b Date) string {
	if a == b {
		return Human(a)
	}
	if a.HasTime && b.HasTime && a.Year == b.Year && a.Month == b.Month && a.Day == b.Day {
		return Human(a) + " - " + b.Wall().Format("15:04")
	}
	return Human(a) + " - " + Human(b)
}

// HumanSize returns a file size for display.
func HumanSize(bytes int64) string {
	switch {
	case bytes < 1e6:
		return fmt.Sprintf("%d KB", (bytes+999)/1000)
	case bytes < 1e9:
		return fmt.Sprintf("%.1f MB", float64(bytes)/1e6)
	}
	return fmt.Sprintf("%.1f GB", float64(bytes)/1e9)
}
