package library

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"darkroom/internal/filename"
	"darkroom/internal/inbox"
	"darkroom/internal/media"
)

type world struct {
	t    *testing.T
	root string
	meta map[string]media.Meta
}

func newWorld(t *testing.T) *world {
	d, _ := filepath.EvalSymlinks(t.TempDir())
	for _, s := range []string{"inbox", "2del", "lib"} {
		os.Mkdir(filepath.Join(d, s), 0o755)
	}
	return &world{t, d, map[string]media.Meta{}}
}

func (w *world) add(p, content, date string) {
	full := filepath.Join(w.root, p)
	os.MkdirAll(filepath.Dir(full), 0o755)
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		w.t.Fatal(err)
	}
	w.meta[full] = media.Meta{Original: date}
}

func (w *world) plan(d Details, only ...string) ([]Entry, error) {
	w.t.Helper()
	for i := range only {
		only[i] = filepath.Join(w.root, "inbox", only[i])
	}
	r, err := inbox.Scan(inbox.Options{Inbox: w.root + "/inbox", Library: w.root + "/lib", Only: only, Now: time.Now(), Zone: time.UTC,
		ReadMeta: func([]string) (map[string]media.Meta, error) { return w.meta, nil }})
	if err != nil {
		w.t.Fatal(err)
	}
	return Plan(w.root+"/lib", r.Units, d)
}

func (w *world) importer() *Importer {
	return &Importer{Inbox: w.root + "/inbox", Trash: w.root + "/2del", Library: w.root + "/lib"}
}

func (w *world) run(d Details, only ...string) error {
	w.t.Helper()
	p, err := w.plan(d, only...)
	if err != nil {
		return err
	}
	_, err = w.importer().Run(p)
	return err
}

// files lists everything as "path=content", without the .photo folder.
func (w *world) files() []string {
	var out []string
	filepath.WalkDir(w.root, func(p string, d fs.DirEntry, err error) error {
		if d.Name() == ".photo" {
			return fs.SkipDir
		}
		if !d.IsDir() {
			b, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(w.root, p)
			out = append(out, rel+"="+string(b))
		}
		return nil
	})
	return out
}

func (w *world) want(want ...string) {
	w.t.Helper()
	slices.Sort(want)
	got := w.files()
	slices.Sort(got)
	if !slices.Equal(got, want) {
		w.t.Errorf("\n got %s\nwant %s", strings.Join(got, "\n     "), strings.Join(want, "\n     "))
	}
}

const noon = "2025:12:12 12:00:00"

func TestImport(t *testing.T) {
	w := newWorld(t)
	w.add("inbox/phone/IMG_1.HEIC", "live", noon)
	w.add("inbox/phone/IMG_1.MOV", "live video", noon)
	w.add("inbox/burst.jpg", "burst", noon)
	w.add("inbox/other/copy.heic", "live", noon)
	w.add("inbox/notes.txt", "keep me", "")
	w.add("2del/burst.jpg", "older", "")
	old := time.Date(2019, 1, 2, 3, 4, 5, 0, time.UTC)
	os.Chtimes(w.root+"/inbox/burst.jpg", old, old)
	if err := w.run(Details{Description: "Lunch", Tags: []string{"Food"}, People: []string{"June"}, Album: "Italy Trip"}); err != nil {
		t.Fatal(err)
	}
	dir := "lib/2025/2025-12 italy-trip/2025-12-12_120000"
	w.want(
		dir+" lunch -- food @june.jpg=burst",
		dir+"-2 lunch -- food @june.heic=live",
		dir+"-2 lunch -- food @june.mov=live video",
		"2del/burst.jpg=older", "2del/burst (2).jpg=burst",
		"2del/phone/IMG_1.HEIC=live", "2del/phone/IMG_1.MOV=live video", "2del/other/copy.heic=live",
		"inbox/notes.txt=keep me",
	)
	if info, _ := os.Stat(filepath.Join(w.root, dir+" lunch -- food @june.jpg")); !info.ModTime().Equal(old) {
		t.Error("modified date was not kept")
	}
	log, _ := os.ReadFile(w.root + "/lib/.photo/journal.jsonl")
	if n := strings.Count(string(log), "\n"); n != 7 { // 3 copied, 4 set aside
		t.Errorf("journal has %d lines, want 7:\n%s", n, log)
	}
	if left, _ := os.ReadDir(w.root + "/lib/.photo/tmp"); len(left) != 0 {
		t.Error("temporary files were left behind")
	}
}

func TestDamagedCopyLeavesEverythingAlone(t *testing.T) {
	w := newWorld(t)
	w.add("inbox/a.jpg", "original", noon)
	p, err := w.plan(Details{})
	if err != nil {
		t.Fatal(err)
	}
	im := w.importer()
	im.tamper = func(path string) { os.WriteFile(path, []byte("0riginal"), 0o644) }
	if n, err := im.Run(p); err == nil || n != 0 || !strings.Contains(err.Error(), "does not match") {
		t.Errorf("Run = %d, %v", n, err)
	}
	w.want("inbox/a.jpg=original")
}

func TestSourceChangedSincePlanning(t *testing.T) {
	w := newWorld(t)
	w.add("inbox/a.jpg", "original", noon)
	p, _ := w.plan(Details{})
	w.add("inbox/a.jpg", "edited since", noon)
	if _, err := w.importer().Run(p); err == nil {
		t.Error("want an error")
	}
	w.want("inbox/a.jpg=edited since")
}

func TestNeverOverwrites(t *testing.T) {
	w := newWorld(t)
	w.add("inbox/a.jpg", "new", noon)
	p, _ := w.plan(Details{})
	w.add("lib/2025/2025-12/2025-12-12_120000.jpg", "appeared later", "")
	if _, err := w.importer().Run(p); err == nil {
		t.Error("want an error")
	}
	w.want("inbox/a.jpg=new", "lib/2025/2025-12/2025-12-12_120000.jpg=appeared later")
	if err := w.run(Details{}); err != nil { // planning again finds a free name
		t.Fatal(err)
	}
	w.want("2del/a.jpg=new", "lib/2025/2025-12/2025-12-12_120000.jpg=appeared later", "lib/2025/2025-12/2025-12-12_120000-2.jpg=new")
}

// An interrupted run leaves a filed copy, or half a Live Photo, behind.
func TestResumeAfterInterruption(t *testing.T) {
	w := newWorld(t)
	w.add("inbox/a.heic", "photo", noon)
	w.add("inbox/a.mov", "the video", noon)
	w.add("lib/2025/2025-12/2025-12-12_120000 x.heic", "photo", "")
	w.add("lib/.photo/tmp/.copy-123", "partial", "")
	if err := w.run(Details{Description: "X"}); err != nil {
		t.Fatal(err)
	}
	w.want("2del/a.heic=photo", "2del/a.mov=the video",
		"lib/2025/2025-12/2025-12-12_120000 x.heic=photo", "lib/2025/2025-12/2025-12-12_120000 x.mov=the video")
	if _, err := os.Stat(w.root + "/lib/.photo/tmp/.copy-123"); err == nil {
		t.Error("stale temporary file was not removed")
	}
}

// A library video that was edited must not stop the original from being filed,
// or anything else in the same import.
func TestPartnerNameTaken(t *testing.T) {
	w := newWorld(t)
	dir := "lib/2025/2025-12 trip/2025-12-12_120000"
	w.add(dir+" x -- sea.heic", "photo", "")
	w.add(dir+" x -- sea.mov", "trimmed", "")
	w.add("inbox/a.heic", "photo", noon)
	w.add("inbox/a.mov", "the video", noon)
	w.add("inbox/b.jpg", "unrelated", noon)
	w.must(w.run(Details{Description: "x", Tags: []string{"sea"}}))
	w.want("2del/a.heic=photo", "2del/a.mov=the video", "2del/b.jpg=unrelated",
		dir+" x -- sea.heic=photo", dir+" x -- sea.mov=trimmed", dir+"-2 x -- sea.mov=the video",
		"lib/2025/2025-12/2025-12-12_120000 x -- sea.jpg=unrelated")
}

// Photos named by hand keep those details, and a copy elsewhere in the library,
// such as a backup, does not stop new details from being saved.
func TestNamedByHand(t *testing.T) {
	name := "2020-10-25 colosseum -- rome @june.jpg"
	backup := "lib/backup/2020/25-10-2020 italy/" + name
	filed := "lib/2020/2020-10/"
	for _, tc := range []struct {
		what   string
		d      Details
		inbox  string
		copies string // in the library already
		want   string // new in the library, or "" for nothing
	}{
		{"no copy", Details{}, name, "", filed + name},
		{"nothing new", Details{}, name, backup, ""},
		{"same details typed", Details{Description: "Colosseum"}, name, backup, ""},
		{"new tag", Details{Tags: []string{"holiday"}}, name, backup, filed + "2020-10-25 colosseum -- holiday rome @june.jpg"},
		{"new description", Details{Description: "at last"}, name, backup, filed + "2020-10-25 at last -- rome @june.jpg"},
		{"new album", Details{Album: "rome"}, name, backup, "lib/2020/2020-10 rome/" + name},
		{"new date", Details{Date: &filename.Date{Year: 2019}}, name, backup, "lib/2019/2019 colosseum -- rome @june.jpg"},
		{"plain name, nothing typed", Details{Date: nil}, "IMG_20201025.jpg", backup, ""},
		{"plain name, typed", Details{Description: "sunset"}, "IMG_20201025.jpg", backup, filed + "2020-10-25 sunset.jpg"},
		{"tag taken off", Details{Description: "colosseum", People: []string{"june"},
			Shown: Known{"colosseum", []string{"rome"}, []string{"june"}}}, name, backup, filed + "2020-10-25 colosseum -- @june.jpg"},
		{"month only", Details{}, "2020-10 colosseum.jpg", "", filed + "2020-10 colosseum.jpg"},
		{"named by a camera app", Details{}, "2020-10-25 14.32.05.jpg", "", filed + "2020-10-25_143205.jpg"},
	} {
		w := newWorld(t)
		w.add("inbox/"+tc.inbox, "photo", "")
		want := []string{"2del/" + tc.inbox + "=photo"}
		if tc.copies != "" {
			w.add(tc.copies, "photo", "")
			want = append(want, tc.copies+"=photo")
		}
		if tc.want != "" {
			want = append(want, tc.want+"=photo")
		}
		if err := w.run(tc.d); err != nil {
			t.Errorf("%s: %v", tc.what, err)
		}
		t.Log(tc.what)
		w.want(want...)

		// If only the original was left to set aside, repeating files nothing.
		w.add("inbox/"+tc.inbox, "photo", "")
		w.must(os.Remove(w.root + "/2del/" + tc.inbox))
		if err := w.run(tc.d); err != nil {
			t.Errorf("%s, again: %v", tc.what, err)
		}
		w.want(want...)
	}
}

func TestDates(t *testing.T) {
	w := newWorld(t)
	w.add("inbox/good.jpg", "1", noon)
	w.add("inbox/unknown.jpg", "22", "")
	var unsure *UncertainError
	if err := w.run(Details{}); !errors.As(err, &unsure) || len(unsure.Units) != 1 {
		t.Fatalf("err = %v", err)
	}
	w.want("inbox/good.jpg=1", "inbox/unknown.jpg=22") // all or nothing
	if err := w.run(Details{Shift: -25 * time.Hour}, "good.jpg"); err != nil {
		t.Fatal(err)
	}
	d, _ := filename.ParseDate("1998")
	if err := w.run(Details{Date: &d}, "unknown.jpg"); err != nil {
		t.Fatal(err)
	}
	w.want("2del/good.jpg=1", "2del/unknown.jpg=22", "lib/2025/2025-12/2025-12-11_110000.jpg=1", "lib/1998/1998.jpg=22")
}

func TestAlbumFolders(t *testing.T) {
	w := newWorld(t)
	os.MkdirAll(w.root+"/lib/2025/2025-12 trip", 0o755)
	os.MkdirAll(w.root+"/lib/2019/2019-06 trip", 0o755)
	for _, tc := range []struct{ date, album, want string }{
		{"2025-12-30", "Trip", "2025/2025-12 trip"},
		{"2026-01-02", "trip", "2025/2025-12 trip"}, // over new year
		{"2026-03-02", "trip", "2026/2026-03 trip"}, // a different one
		{"2026-03-02", "2025-12 trip", "2025/2025-12 trip"},
		{"2019", "trip", "2019/2019-06 trip"},
		{"1998", "Old Scans", "1998/1998 old-scans"},
	} {
		d, _ := filename.ParseDate(tc.date)
		n := namer{root: w.root + "/lib"}
		got, err := n.album(tc.album, []filename.Date{d})
		if err != nil || got != filepath.Join(w.root, "lib", tc.want) {
			t.Errorf("%s %q = %s, %v; want %s", tc.date, tc.album, got, err, tc.want)
		}
	}
	n := namer{root: w.root}
	d, _ := filename.ParseDate("2025")
	for _, bad := range []string{"???", "2025-13 trip"} {
		if got, err := n.album(bad, []filename.Date{d}); err == nil {
			t.Errorf("album %q = %s, want an error", bad, got)
		}
	}
	if got, err := n.album("../../etc", []filename.Date{d}); err == nil && filepath.Dir(got) != filepath.Join(w.root, "2025") {
		t.Errorf("album escaped the library: %s", got)
	}
}

func TestSecondImportIsLockedOut(t *testing.T) {
	w := newWorld(t)
	w.add("inbox/a.jpg", "1", noon)
	w.add("inbox/b.jpg", "2", noon)
	p, _ := w.plan(Details{})
	im := w.importer()
	var second error
	im.Report = func(Entry) {
		if second == nil {
			_, second = w.importer().Run(nil)
		}
	}
	if _, err := im.Run(p); err != nil {
		t.Fatal(err)
	}
	if second == nil {
		t.Error("a second import ran at the same time")
	}
}

func TestPrivatePhotosStayPrivate(t *testing.T) {
	w := newWorld(t)
	for name, mode := range map[string]os.FileMode{"private": 0o600, "shared": 0o644, "locked": 0o400} {
		w.add("inbox/"+name+".jpg", name, noon)
		os.Chmod(w.root+"/inbox/"+name+".jpg", mode)
		w.must(w.run(Details{Description: name}))
		info, err := os.Stat(w.root + "/lib/2025/2025-12/2025-12-12_120000 " + name + ".jpg")
		if want := mode | 0o600; err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v, %v; want %v", name, info.Mode().Perm(), err, want)
		}
	}
	if info, _ := os.Stat(w.root + "/lib/.photo"); info.Mode().Perm() != 0o700 {
		t.Errorf(".photo folder: %v", info.Mode().Perm())
	}
}
