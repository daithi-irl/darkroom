package viewer

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLastPath(t *testing.T) {
	d := t.TempDir()
	real, _ := filepath.EvalSymlinks(d)
	os.Mkdir(d+"/disk", 0o755)
	os.Symlink(d+"/disk", d+"/link")
	os.WriteFile(d+"/disk/a.png", nil, 0o644)
	for p, want := range map[string]string{
		d + "/link/a.png":    real + "/disk/a.png",
		d + "/link/gone.png": real + "/disk/gone.png",
		d + "/none/gone.png": d + "/none/gone.png",
	} {
		if got := lastPath(p); got != want {
			t.Errorf("%s = %s, want %s", p, got, want)
		}
	}
}

// Drives the real Preview app, so it only runs when asked:
//
//	PHOTO_PREVIEW_TEST=1 go test ./internal/viewer
func TestPreview(t *testing.T) {
	if os.Getenv("PHOTO_PREVIEW_TEST") == "" {
		t.Skip("set PHOTO_PREVIEW_TEST=1 to drive the real Preview app")
	}
	dir := t.TempDir()
	var paths []string
	for _, name := range []string{"one.png", `it's "two" é.png`, "three.png"} {
		p := filepath.Join(dir, name)
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, image.NewGray(image.Rect(0, 0, 300, 200))); err != nil {
			t.Fatal(err)
		}
		f.Close()
		paths = append(paths, p)
	}
	v := New("")
	t.Cleanup(func() { v.Close(paths...) })
	isOpen := func(p string) bool {
		real, err := realPath(p)
		if err != nil {
			t.Fatal(err)
		}
		docs, err := preview.documents()
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range docs {
			if key(d.real) == key(real) {
				return true
			}
		}
		return false
	}

	if err := v.Open(paths...); err != nil {
		t.Fatal(err)
	}
	if err := v.Close(paths[0], paths[1]); err != nil {
		t.Fatal(err)
	}
	if isOpen(paths[0]) || isOpen(paths[1]) {
		t.Error("closed files are still open")
	}
	if !isOpen(paths[2]) {
		t.Error("Close also closed a file it was not given")
	}
	renamed := filepath.Join(dir, "renamed.png")
	if err := os.Rename(paths[2], renamed); err != nil {
		t.Fatal(err)
	}
	paths = []string{renamed}
	// Preview notices a rename a moment later. Until then Close cannot match
	// the file, which is why callers must close files before moving them.
	start := time.Now()
	for !isOpen(renamed) {
		if time.Since(start) > 10*time.Second {
			t.Fatal("Preview never noticed the rename")
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Logf("Preview noticed the rename after %v", time.Since(start).Round(time.Millisecond))
	if err := v.Close(renamed); err != nil {
		t.Fatal(err)
	}
	if isOpen(renamed) {
		t.Error("file renamed while open was not closed")
	}
	if err := v.Open(filepath.Join(dir, "missing.png")); err == nil {
		t.Error("opening a missing file should fail")
	}

	// Deleting a photo that is on screen must not stop the others closing.
	other := filepath.Join(dir, "other.png")
	data, _ := os.ReadFile(renamed)
	os.WriteFile(other, data, 0o644)
	paths = []string{renamed, other}
	if err := v.Open(paths...); err != nil {
		t.Fatal(err)
	}
	os.Remove(renamed)
	if err := v.Close(paths...); err != nil {
		t.Errorf("closing after a deletion: %v", err)
	}
	if isOpen(other) {
		t.Error("the other photo is still open")
	}
}

// Set PHOTO_VIDEO_TEST to a playable video to drive QuickTime Player.
func TestQuickTime(t *testing.T) {
	src := os.Getenv("PHOTO_VIDEO_TEST")
	if src == "" {
		t.Skip("set PHOTO_VIDEO_TEST to a video file")
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	var paths []string
	for _, name := range []string{"one.mov", "two é.mov"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	v := New("")
	t.Cleanup(func() { v.Close(paths...) })
	count := func() (n int) {
		docs, err := quicktime.documents()
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range docs {
			for _, p := range paths {
				if real, _ := realPath(p); key(real) == key(d.real) {
					n++
				}
			}
		}
		return n
	}
	if err := v.Open(paths...); err != nil {
		t.Fatal(err)
	}
	if err := v.Close(paths[1]); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 1 {
		t.Errorf("%d videos open after closing one of two", n)
	}
	if err := v.Close(paths[0]); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 0 {
		t.Errorf("%d videos still open", n)
	}
}
