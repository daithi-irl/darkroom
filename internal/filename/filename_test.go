package filename

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func date(t testing.TB, s string) Date {
	t.Helper()
	d, err := ParseDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestFormatAndParse(t *testing.T) {
	full := date(t, "2025-12-12_143205")
	for want, n := range map[string]Name{
		"2025-12-12_143205 pompeii italy graffiti -- historical travel @june @mary-smith.heic": {Date: full, Description: "Pompeii  Italy graffiti", Tags: []string{"travel", "Historical", "travel"}, People: []string{"@June", "Mary Smith"}, Ext: ".HEIC"},
		"2025-12-12_143205-2 burst.jpg":        {Date: full, Seq: 2, Description: "burst", Ext: "jpg"},
		"1998-07-04-12.jpg":                    {Date: date(t, "1998-07-04"), Seq: 12, Ext: "jpg"},
		"1998-07-012 scan.jpg":                 {Date: date(t, "1998-07"), Seq: 12, Description: "scan", Ext: "jpg"},
		"1998-012 scan.jpg":                    {Date: date(t, "1998"), Seq: 12, Description: "scan", Ext: "jpg"},
		"1998-12 scan.jpg":                     {Date: date(t, "1998-12"), Description: "scan", Ext: "jpg"},
		"2025-12-12_143205.mov":                {Date: full, Ext: "mov"},
		"2025-12-12_143205 -- new-york.mov":    {Date: full, Tags: []string{"New York"}, Ext: "mov"},
		"2025-12-12_143205 -- @june.mov":       {Date: full, People: []string{"june"}, Ext: "mov"},
		"2025-12-12_143205 st. ives v1.2.jpg":  {Date: full, Description: "St. Ives v1.2", Ext: "jpg"},
		"2025-12-12_143205 a - b @ home.jpg":   {Date: full, Description: "a -- b @ home", Ext: "jpg"},
		"2025-12-12_143205 what now a b.jpg":   {Date: full, Description: "what? now: a/b", Ext: "jpg"},
		"2025-12-12_143205 café 東京 -- été.jpg": {Date: full, Description: "Cafe\u0301 東京", Tags: []string{"E\u0301te\u0301"}, Ext: "jpg"},
	} {
		t.Run(want, func(t *testing.T) {
			got, err := n.Format()
			if err != nil || got != want {
				t.Fatalf("Format = %q, %v\nwant     %q", got, err, want)
			}
			norm, _ := n.Normalize()
			back, err := Parse("/some/dir/" + got)
			if err != nil || !reflect.DeepEqual(back, norm) {
				t.Errorf("Parse = %+v, %v\nwant    %+v", back, err, norm)
			}
		})
	}
}

func TestParseHandEdited(t *testing.T) {
	n, err := Parse("2025-12-12  Pompeii -- @June Travel.JPG")
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := n.Format(); s != "2025-12-12 pompeii -- travel @june.jpg" {
		t.Errorf("got %q", s)
	}
}

func TestParseRejects(t *testing.T) {
	for _, s := range []string{
		"IMG_4821.HEIC", "IMG-20140312-WA0001.jpg", "notes", "2025-12-12", ".jpg",
		"2025-13-01 x.jpg", "2025-02-30 x.jpg", "2025-00 x.jpg", "2025-12-12_250000 x.jpg",
		"2025-12-12_143205-1 x.jpg", "2025-12-12-99999999999999999999.jpg", "20251212 x.jpg",
		"2025-12-12 x -- @.jpg",
	} {
		if n, err := Parse(s); !errors.Is(err, ErrFormat) {
			t.Errorf("Parse(%q) = %+v, %v; want ErrFormat", s, n, err)
		}
	}
}

func TestFormatRejects(t *testing.T) {
	d := date(t, "2025")
	for _, n := range []Name{
		{Ext: "jpg"},
		{Date: d},
		{Date: d, Ext: "a/b"},
		{Date: d, Ext: "jpg", Seq: 1},
		{Date: d, Ext: "jpg", Description: "???"},
		{Date: d, Ext: "jpg", Tags: []string{"--"}},
		{Date: d, Ext: "jpg", People: []string{"@"}},
		{Date: Date{Year: 2025, Day: 3}, Ext: "jpg"},
	} {
		if s, err := n.Format(); err == nil {
			t.Errorf("%+v gave %q, want an error", n, s)
		}
	}
}

func TestLengthLimitCountsBytes(t *testing.T) {
	n := Name{Date: date(t, "2025"), Description: strings.Repeat("a", 246), Ext: "jpg"}
	if s, err := n.Format(); err != nil || len(s) != MaxBytes {
		t.Fatalf("len %d, %v", len(s), err)
	}
	n.Description = strings.Repeat("a", 245) + "é"
	_, err := n.Format()
	var long *TooLongError
	if !errors.As(err, &long) || long.Over != 1 {
		t.Errorf("err = %v, want 1 byte over", err)
	}
}

// Any input that can be written must be read back exactly.
func FuzzRoundTrip(f *testing.F) {
	f.Add("a -- b", "New York", "@June", 0, true)
	f.Add("- -- -", "--x", "a@b", 12, false)
	f.Add("İstanbul\u200d", "ǅ", "e\u0301", 2, true)
	f.Fuzz(func(t *testing.T, desc, tag, person string, seq int, full bool) {
		d := Date{Year: 1998}
		if full {
			d = Date{Year: 2025, Month: 12, Day: 12, HasTime: true, Hour: 1}
		}
		n := Name{Date: d, Seq: seq, Description: desc, Tags: []string{tag}, People: []string{person}, Ext: "jpg"}
		s, err := n.Format()
		if err != nil {
			return
		}
		if strings.ContainsAny(s, "/\\:*?\"<>|\x00") {
			t.Fatalf("unsafe name %q", s)
		}
		want, _ := n.Normalize()
		got, err := Parse(s)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%q\n got %+v, %v\nwant %+v", s, got, err, want)
		}
	})
}
