package media

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

var (
	rome = time.FixedZone("CET", 3600)
	now  = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	mod  = time.Date(2020, 5, 6, 22, 30, 0, 0, time.UTC)
)

func TestPickDate(t *testing.T) {
	for _, tc := range []struct {
		name    string
		m       Meta
		want    string
		confirm bool
	}{
		{"IMG_1.HEIC", Meta{Original: "2025:12:12 14:32:05"}, "2025-12-12_143205", false},
		{"IMG_20140312_143205.jpg", Meta{Original: "2014:03:12 09:00:00"}, "2014-03-12_090000", false},
		{"scan.tif", Meta{Original: "1975"}, "1975", false},
		{"IMG_1.MOV", Meta{VideoLocal: "2025:12:12 14:32:05-05:00", VideoUTC: "2025:12:12 19:32:05"}, "2025-12-12_143205", false},
		{"clip.mp4", Meta{VideoUTC: "2025:12:12 23:30:00"}, "2025-12-13_003000", false},
		{"VID_20140312_143205.mp4", Meta{VideoUTC: "2014:03:12 13:32:09"}, "2014-03-12_143205", false},
		{"PXL_20210102_233005123.mp4", Meta{}, "2021-01-03_003005", false},
		{"IMG-20140312-WA0001.jpg", Meta{}, "2014-03-12", false},
		{"WhatsApp Image 2020-01-02 at 14.05.33.jpeg", Meta{}, "2020-01-02_140533", false},
		{"Screenshot 2025-12-12 at 2.32.05\u202fPM.png", Meta{}, "2025-12-12_143205", false},
		{"Screenshot 2025-12-12 at 12.02.05 AM.png", Meta{}, "2025-12-12_000205", false},
		{"2014-03-12 14.32.05-2.jpg", Meta{}, "2014-03-12_143205", false},
		{"IMG_20140312_999999.jpg", Meta{}, "2014-03-12", false},
		{"1520140312143205.jpg", Meta{}, "2020-05-06_233000", true},
		{"IMG_4821.jpg", Meta{}, "2020-05-06_233000", true},
		{"IMG_4821.jpg", Meta{Digitized: "2019:01:02 03:04:05"}, "2019-01-02_030405", true},
		{"a.mov", Meta{VideoUTC: "1904:01:01 00:00:00"}, "2020-05-06_233000", true},
		{"a.jpg", Meta{Original: "0000:00:00 00:00:00"}, "2020-05-06_233000", true},
		{"a.jpg", Meta{Original: "2099:01:01 00:00:00"}, "2020-05-06_233000", true},
	} {
		got := PickDate(File{Path: "/x/20010101/" + tc.name, ModTime: mod}, tc.m, now, rome)
		if got.Date.String() != tc.want || got.Confirm != tc.confirm {
			t.Errorf("%s %+v\n got %s (%s, confirm %v)\nwant %s (confirm %v)", tc.name, tc.m, got.Date, got.Source, got.Confirm, tc.want, tc.confirm)
		}
	}
}

func TestWalk(t *testing.T) {
	d := t.TempDir()
	for _, p := range []string{"a.JPG", "sub/b.mov", "notes.txt", ".hidden.jpg", ".c.heic.icloud", ".git/x.jpg", "My.photoslibrary/originals/z.heic",
		"Old.APLIBRARY/z.jpg", "2025-12 st.-mary's-library/c.jpg"} {
		os.MkdirAll(filepath.Dir(filepath.Join(d, p)), 0o755)
		os.WriteFile(filepath.Join(d, p), []byte("x"), 0o644)
	}
	os.WriteFile(filepath.Join(d, "empty.jpg"), nil, 0o644)
	os.Symlink(filepath.Join(d, "a.JPG"), filepath.Join(d, "link.jpg"))
	l, err := Walk(d)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Files) != 3 || l.Files[1].Kind != Photo || l.Files[2].Kind != Video {
		t.Errorf("files = %+v", l.Files)
	}
	if len(l.Others) != 1 || len(l.Problems) != 5 {
		t.Errorf("others %q\nproblems %q", l.Others, l.Problems)
	}
}

func TestReadMetaWithExifTool(t *testing.T) {
	if _, err := exec.LookPath("exiftool"); err != nil {
		t.Skip("exiftool not installed")
	}
	d := t.TempDir()
	good, bad := filepath.Join(d, "é # one.jpg"), filepath.Join(d, "bad.jpg")
	WriteTestJPEG(t, good, 1)
	os.WriteFile(bad, []byte("junk"), 0o644)
	if out, err := exec.Command("exiftool", "-q", "-overwrite_original", "-EXIF:DateTimeOriginal=2025:12:12 14:32:05",
		"-GPSLatitude=33.5", "-GPSLatitudeRef=S", "-GPSLongitude=70.6", "-GPSLongitudeRef=W", "-Model=12", good).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	got, err := ReadMeta([]string{good, bad, filepath.Join(d, "gone.jpg")})
	if err != nil {
		t.Fatal(err)
	}
	m := got[good]
	if m.Original != "2025:12:12 14:32:05" || !m.HasGPS || m.Lat != -33.5 || m.Lon != -70.6 || m.Camera != "12" {
		t.Errorf("meta = %+v", m)
	}
}

// A name must never be able to add options to ExifTool's input.
func TestReadMetaRefusesLineBreaks(t *testing.T) {
	if _, err := exec.LookPath("exiftool"); err != nil {
		t.Skip("exiftool not installed")
	}
	d := t.TempDir()
	t.Chdir(d)
	p := filepath.Join(d, "x.jpg\n-if\nsystem(q(touch INJECTED))\n-q.jpg")
	WriteTestJPEG(t, p, 1)
	if _, err := ReadMeta([]string{p}); err == nil {
		t.Error("want an error")
	}
	if _, err := os.Stat("INJECTED"); err == nil {
		t.Error("the name ran a command")
	}
}
