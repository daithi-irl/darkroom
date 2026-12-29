package inbox

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"darkroom/internal/filename"
	"darkroom/internal/media"
)

type fixture struct {
	t          *testing.T
	inbox, lib string
	meta       map[string]media.Meta
}

func setup(t *testing.T) *fixture {
	d, _ := filepath.EvalSymlinks(t.TempDir())
	f := &fixture{t, d + "/inbox", d + "/lib", map[string]media.Meta{}}
	os.Mkdir(f.inbox, 0o755)
	os.Mkdir(f.lib, 0o755)
	return f
}

func (f *fixture) add(p, content string, m media.Meta) {
	full := filepath.Join(f.inbox, p)
	os.MkdirAll(filepath.Dir(full), 0o755)
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
	f.meta[full] = m
}

func (f *fixture) scan(only ...string) *Result {
	f.t.Helper()
	for i := range only {
		only[i] = filepath.Join(f.inbox, only[i])
	}
	r, err := Scan(Options{Inbox: f.inbox, Library: f.lib, Only: only, Now: time.Now(), Zone: time.UTC,
		ReadMeta: func(ps []string) (map[string]media.Meta, error) { return f.meta, nil }})
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

// describe lists units as "main+partner(=duplicates)[lib]".
func (f *fixture) describe(r *Result) string {
	var out []string
	for _, u := range r.Units {
		var parts []string
		for _, it := range u.Items {
			s, _ := filepath.Rel(f.inbox, it.Path)
			for _, d := range it.Dups {
				p, _ := filepath.Rel(f.inbox, d.Path)
				s += "=" + p
			}
			if len(it.InLibrary) > 0 {
				s += "[lib]"
			}
			parts = append(parts, s)
		}
		out = append(out, strings.Join(parts, "+"))
	}
	return strings.Join(out, " ")
}

func (f *fixture) want(r *Result, want string) {
	f.t.Helper()
	if got := f.describe(r); got != want {
		f.t.Errorf("\n got %s\nwant %s", got, want)
	}
}

func at(s string) media.Meta { return media.Meta{Original: s} }

func TestDuplicates(t *testing.T) {
	f := setup(t)
	f.add("a.jpg", "same", media.Meta{})
	f.add("z/IMG_20140312_143205.jpg", "same", media.Meta{})
	f.add("b.jpg", "diff", media.Meta{}) // same size, different content
	f.add("c.jpg", "archived", media.Meta{})
	os.WriteFile(f.lib+"/2020 x.jpg", []byte("archived"), 0o644)
	r := f.scan()
	// The copy whose name holds a date is kept.
	if got := f.describe(r); !strings.Contains(got, "z/IMG_20140312_143205.jpg=a.jpg") || !strings.Contains(got, "c.jpg[lib]") || len(r.Units) != 3 {
		t.Error(got)
	}
	// Naming a particular copy uses that one, but still with the best date.
	r = f.scan("a.jpg")
	f.want(r, "a.jpg=z/IMG_20140312_143205.jpg")
	if d := r.Units[0].Taken.Date.String(); d != "2014-03-12_143205" {
		t.Error(d)
	}
}

func TestPairs(t *testing.T) {
	f := setup(t)
	id := func(s, d string) media.Meta { return media.Meta{Original: d, ContentID: s} }
	f.add("1.HEIC", "a1", id("X", "2020:01:01 10:00:00"))
	f.add("1.MOV", "a22", media.Meta{ContentID: "X"})
	f.add("2.jpg", "b1", at("2020:01:02 10:00:00")) // RAW + JPEG
	f.add("2.dng", "b22", at("2020:01:02 10:00:00"))
	f.add("3.jpg", "c1", at("2020:01:03 10:00:00")) // reused camera name
	f.add("3.mov", "c22", media.Meta{VideoLocal: "2020:01:04 10:00:00"})
	f.add("4.jpg", "d1", at("2020:01:05 10:00:00")) // video only has UTC
	f.add("4.mov", "d22", media.Meta{VideoUTC: "2020:01:05 15:30:02"})
	f.add("5.jpg", "e1", id("Y", "2020:01:06 10:00:00")) // IDs disagree
	f.add("5.mov", "e22", media.Meta{ContentID: "Z", VideoLocal: "2020:01:06 10:00:01"})
	f.want(f.scan(), "1.HEIC+1.MOV 2.dng+2.jpg 3.jpg 3.mov 4.jpg+4.mov 5.jpg 5.mov")
	f.want(f.scan("1.MOV"), "1.HEIC+1.MOV")
	f.want(f.scan("3.jpg"), "3.jpg")
}

func TestSelection(t *testing.T) {
	f := setup(t)
	f.add("trip/a.jpg", "1", at("2020:01:01 10:00:00"))
	f.add("trip/b.jpg", "22", at("2020:01:01 11:00:00"))
	f.add("trip2/c.jpg", "333", at("2020:01:01 12:00:00"))
	f.want(f.scan("trip"), "trip/a.jpg trip/b.jpg")
	os.WriteFile(f.lib+"/x.jpg", []byte("x"), 0o644)
	for _, bad := range []string{f.lib + "/x.jpg", f.inbox + "/none.jpg"} {
		if _, err := Scan(Options{Inbox: f.inbox, Only: []string{bad}, Zone: time.UTC, ReadMeta: media.ReadMeta}); err == nil {
			t.Errorf("%s should be refused", bad)
		}
	}
}

func unit(date string, confirm bool, gps ...float64) *Unit {
	d, err := filename.ParseDate(date)
	if err != nil {
		panic(err)
	}
	it := &Item{}
	if len(gps) == 2 {
		it.Meta = media.Meta{HasGPS: true, Lat: gps[0], Lon: gps[1]}
	}
	return &Unit{Items: []*Item{it}, Taken: media.Taken{Date: d, Confirm: confirm}}
}

func TestGroups(t *testing.T) {
	groups := GroupUnits([]*Unit{
		unit("2020", false),
		unit("2020-01-01", false), // joins the event that day
		unit("2020-01-01_200000", false),
		unit("2020-01-01_210000", true), // weak date: apart
		unit("2020-01-02_013000", false),
		unit("2020-01-02_120000", false, 53.35, -6.26), // Dublin, after a long gap
		unit("2020-01-02_130000", false),
		unit("2020-01-02_140000", false, 53.30, -6.13), // nearby
		unit("2020-01-02_160000", false, 51.50, -0.12), // London
		unit("2020-02", false),
	}, DefaultGap)
	var got []string
	for _, g := range groups {
		got = append(got, fmt.Sprintf("%s..%s:%d", g.First(), g.Last(), len(g.Units)))
	}
	want := "2020..2020:1 2020-01-01_200000..2020-01-02_013000:3 2020-01-01_210000..2020-01-01_210000:1 " +
		"2020-01-02_120000..2020-01-02_140000:3 2020-01-02_160000..2020-01-02_160000:1 2020-02..2020-02:1"
	if s := strings.Join(got, " "); s != want {
		t.Errorf("\n got %s\nwant %s", s, want)
	}
}
