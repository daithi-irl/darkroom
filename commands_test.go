package main

import (
	"errors"
	"image"
	"image/jpeg"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// lab is a set of directories to run commands in.
type lab struct {
	t   *testing.T
	dir string
	env map[string]string
}

func newLab(t *testing.T) *lab {
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l := &lab{t, d, map[string]string{"PHOTO_INBOX": d + "/inbox", "PHOTO_TRASH": d + "/2del", "PHOTO_LIBRARY": d + "/lib"}}
	for _, p := range l.env {
		os.Mkdir(p, 0o755)
	}
	return l
}

func (l *lab) photo(name string, shade uint8) {
	p := filepath.Join(l.dir, name)
	os.MkdirAll(filepath.Dir(p), 0o755)
	img := image.NewGray(image.Rect(0, 0, 16, 16))
	for i := range img.Pix {
		img.Pix[i] = shade
	}
	f, err := os.Create(p)
	if err == nil {
		err = errors.Join(jpeg.Encode(f, img, nil), f.Close())
	}
	if err != nil {
		l.t.Fatal(err)
	}
}

// run runs a command and returns what it printed.
func (l *lab) run(args ...string) (string, error) {
	var out strings.Builder
	root := newRoot(func(k string) string { return l.env[k] }, nil)
	root.SetArgs(args)
	root.SetOut(&out)
	root.SetIn(strings.NewReader(""))
	err := root.Execute()
	return out.String(), err
}

func (l *lab) must(args ...string) string {
	l.t.Helper()
	out, err := l.run(args...)
	if err != nil {
		l.t.Fatalf("darkroom %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func (l *lab) library() string {
	var out []string
	filepath.WalkDir(l.dir+"/lib/", func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Name() == ".photo" {
			return fs.SkipDir
		}
		if err == nil && !d.IsDir() {
			out = append(out, filepath.Base(p))
		}
		return nil
	})
	return strings.Join(out, " | ")
}

func TestAllMeansTheLatestResults(t *testing.T) {
	l := newLab(t)
	l.photo("lib/2020/2020 beach.jpg", 1)
	l.photo("lib/2020/2020 lunch.jpg", 2)
	l.must("search", "zebra")
	before := l.library()
	for _, args := range [][]string{{"edit", "all", "--tag", "oops", "-y"}, {"show", "all"}, {"show", "1"}} {
		if _, err := l.run(args...); err == nil || !strings.Contains(err.Error(), "found nothing") {
			t.Errorf("%v: %v", args, err)
		}
	}
	if got := l.library(); got != before {
		t.Errorf("photos were renamed: %s", got)
	}
	l.must("search", "beach")
	l.must("edit", "all", "--tag", "sea", "-y")
	if got := l.library(); got != "2020 beach -- sea.jpg | 2020 lunch.jpg" {
		t.Error(got)
	}
}

func TestLibraryBehindSymlink(t *testing.T) {
	l := newLab(t)
	l.env["PHOTO_LIBRARY"] = l.dir + "/link"
	os.Symlink(l.dir+"/lib", l.dir+"/link")
	l.photo("inbox/a.jpg", 1)
	l.must("import", l.dir+"/inbox", "--date", "2020", "--desc", "beach")
	if out := l.must("search", "beach"); !strings.Contains(out, "1 match") {
		t.Error(out)
	}
	l.photo("inbox/again.jpg", 1)
	if out := l.must("import", l.dir+"/inbox", "--date", "2020"); !strings.Contains(out, "already in the library") {
		t.Error(out)
	}
	l.must("edit", l.dir+"/link/2020/2020 beach.jpg", "--tag", "sea", "-y")
	if got := l.library(); got != "2020 beach -- sea.jpg" {
		t.Error(got)
	}
}

// Everything about a photo must come back from the photos and folders alone,
// so that a library copied without its hidden folder loses nothing.
func TestLibraryWithoutItsHiddenFolder(t *testing.T) {
	l := newLab(t)
	l.photo("inbox/a.jpg", 1)
	l.photo("inbox/b.jpg", 2)
	l.must("import", l.dir+"/inbox/a.jpg", "--date", "2025-12-12", "--desc", "pompeii graffiti",
		"--tag", "italy", "--tag", "new york", "--person", "june", "--album", "italy trip")
	l.must("import", l.dir+"/inbox/b.jpg", "--date", "2024-05", "--desc", "lunch", "--tag", "food")


	commands := [][]string{{"tags", "list"}, {"people", "list"}, {"albums"}, {"search"}, {"search", "pompeii"}}
	look := func() string {
		var out string
		for _, c := range commands {
			out += l.must(c...)
		}
		return out
	}
	before := look()
	for _, want := range []string{"new-york", "june", "2025-12 italy-trip", "lunch"} {
		if !strings.Contains(before, want) {
			t.Fatalf("%q is missing before the test starts:\n%s", want, before)
		}
	}

	if err := os.Rename(l.dir+"/lib/.photo", l.dir+"/lost"); err != nil {
		t.Fatal(err)
	}
	if after := look(); after != before {
		t.Errorf("before:\n%s\nafter:\n%s", before, after)
	}

	// Photos already filed are still recognised.
	l.photo("inbox/again.jpg", 1)
	if out := l.must("import", l.dir+"/inbox", "--date", "2025"); !strings.Contains(out, "already in the library") {
		t.Error(out)
	}
}

// A name given up by undo must be free to use again.
func TestRenameAgainAfterUndo(t *testing.T) {
	l := newLab(t)
	l.photo("lib/2020/2020 beach -- sea.jpg", 1)
	for range 2 {
		l.must("tags", "rename", "sea", "ocean", "-y")
		l.must("undo", "-y")
	}
	l.must("tags", "add", "snow")
	l.must("tags", "rename", "snow", "ice", "-y") // on no photo, so only on the list
	if out := l.must("tags", "list"); out != "     0  ice\n     1  sea\n" {
		t.Error(out)
	}
}
