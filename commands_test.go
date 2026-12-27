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
