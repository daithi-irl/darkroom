package index

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"darkroom/internal/filename"
	"darkroom/internal/media"
	"darkroom/internal/place"
)

func TestSearch(t *testing.T) {
	root := t.TempDir()
	reads := 0
	meta := func(ps []string) (map[string]media.Meta, error) {
		reads += len(ps)
		out := map[string]media.Meta{}
		for _, p := range ps {
			if strings.Contains(p, "pompeii") {
				out[p] = media.Meta{HasGPS: true, Lat: 40.75, Lon: 14.48, Camera: "iPhone 15 Pro"}
			}
		}
		return out, nil
	}
	add := func(p string) {
		p = filepath.Join(root, p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	add("2025/2025-12 italy-trip/2025-12-12_143205 pompeii graffiti -- historical italy @june.heic")
	add("2025/2025-12 italy-trip/2025-12-12_143205 pompeii graffiti -- historical italy @june.mov")
	add("2024/2024-05/2024-05-01 café lunch -- food new-york @june @mary-smith.jpg")
	add("1998/1998 beach -- italy-north.jpg")
	add("1998/holiday.jpg")
	open := func() *Index {
		x, err := Open(root, meta)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	x := open()
	date := func(s string) *filename.Date { d, _ := filename.ParseDate(s); return &d }
	pompei, _ := place.Find("pompei")
	for name, tc := range map[string]struct {
		q    Query
		want string // years of the results
	}{
		"everything":     {Query{}, "1998 2024 2025 2025"},
		"word start":     {Query{Text: "graf"}, "2025 2025"},
		"accents":        {Query{Text: "Cafe"}, "2024"},
		"two words":      {Query{Text: "lunch mary"}, "2024"},
		"camera":         {Query{Text: "iphone"}, "2025 2025"},
		"odd characters": {Query{Text: `pompeii" OR (*`}, ""},
		"whole tag":      {Query{Tags: []string{"Italy"}}, "2025 2025"},
		"spaced tag":     {Query{Tags: []string{"new york"}, People: []string{"@june"}}, "2024"},
		"album":          {Query{Album: "italy trip"}, "2025 2025"},
		"from":           {Query{From: date("2024-05-01")}, "2024 2025 2025"},
		"whole year":     {Query{From: date("1998-06"), To: date("1998")}, "1998"},
		"to is included": {Query{To: date("2024-05")}, "1998 2024"},
		"videos":         {Query{Kind: media.Video}, "2025"},
		"near":           {Query{Near: &pompei, WithinKm: 10}, "2025 2025"},
		"limit":          {Query{Limit: 1}, "1998"},
	} {
		hits, _, err := x.Search(tc.q)
		var got []string
		for _, h := range hits {
			got = append(got, filepath.Base(h.Path)[:4])
		}
		if err != nil || strings.Join(got, " ") != tc.want {
			t.Errorf("%s: %v, %v; want %s", name, got, err, tc.want)
		}
	}
	if len(x.Foreign) != 1 || reads != 4 {
		t.Errorf("foreign %v, metadata reads %d", x.Foreign, reads)
	}

	// Changes on disk are noticed, and only new files are read.
	os.Rename(filepath.Join(root, "1998/1998 beach -- italy-north.jpg"), filepath.Join(root, "1998/1998 sea.jpg"))
	x = open()
	if _, n, _ := x.Search(Query{Text: "beach"}); n != 0 {
		t.Error("old name still found")
	}
	if _, n, _ := x.Search(Query{Text: "sea"}); n != 1 || reads != 5 {
		t.Errorf("new name found %d times, reads %d", n, reads)
	}

	// A damaged index is rebuilt.
	os.WriteFile(file(root), []byte("this is not an index, not even slightly"), 0o644)
	x = open()
	if _, n, _ := x.Search(Query{}); n != 4 {
		t.Errorf("%d photos after rebuilding", n)
	}
}
