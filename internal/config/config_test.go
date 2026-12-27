package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(inbox, trash, library string) func(string) string {
	m := map[string]string{InboxVar: inbox, TrashVar: trash, LibraryVar: library}
	return func(k string) string { return m[k] }
}

func TestLoadValid(t *testing.T) {
	d := resolve(t.TempDir())
	c, err := Load(env(d+"/in box/", d+"/2del", d+"/lib"))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Dir(InboxVar); got != filepath.Join(d, "in box") {
		t.Errorf("inbox = %q", got)
	}
	if err := c.Require(Vars...); err != nil {
		t.Error(err)
	}
	if got := c.Missing(); len(got) != 3 {
		t.Errorf("Missing = %v, want all three", got)
	}
	if _, err := os.Stat(d + "/lib"); err == nil {
		t.Error("Load must not create directories")
	}
}

func TestSymlinksAreResolved(t *testing.T) {
	d := resolve(t.TempDir())
	os.Mkdir(d+"/disk", 0o755)
	os.Symlink(d+"/disk", d+"/link")
	if _, err := Load(env(d+"/a", d+"/link/new", d+"/link")); err == nil {
		t.Error("the trash folder is inside the library")
	}
	c, err := Load(env(d+"/a", d+"/b", d+"/link"))
	if err != nil || c.Dir(LibraryVar) != d+"/disk" {
		t.Errorf("library = %q, %v", c.Dir(LibraryVar), err)
	}
}

func TestRequireNamesUnset(t *testing.T) {
	c, err := Load(env(t.TempDir(), "", "  "))
	if err != nil {
		t.Fatal(err)
	}
	err = c.Require(Vars...)
	if err == nil || !strings.Contains(err.Error(), TrashVar) || !strings.Contains(err.Error(), LibraryVar) || strings.Contains(err.Error(), InboxVar) {
		t.Errorf("err = %v", err)
	}
}

func TestHomeExpansion(t *testing.T) {
	home := resolve(t.TempDir())
	t.Setenv("HOME", home)
	c, err := Load(env("~/inbox", "", ""))
	if err != nil || c.Dir(InboxVar) != filepath.Join(home, "inbox") {
		t.Errorf("got %q, %v", c.Dir(InboxVar), err)
	}
}

func TestLoadRejects(t *testing.T) {
	d := t.TempDir()
	os.Mkdir(d+"/real", 0o755)
	os.Symlink(d+"/real", d+"/link")
	os.WriteFile(d+"/file", nil, 0o644)
	for name, tc := range map[string]struct {
		in, trash, lib, want string
	}{
		"same":            {d + "/a", d + "/b", d + "/a", "same directory"},
		"same, case only": {d + "/a", d + "/b", d + "/A", "same directory"},
		"nested":          {d + "/lib/inbox", d + "/b", d + "/lib", "is inside"},
		"nested reversed": {d + "/a", d + "/b", d + "/a/lib", "is inside"},
		"via symlink":     {d + "/link/new/inbox", d + "/b", d + "/real", "is inside"},
		"relative":        {"photos", d + "/b", d + "/lib", "full path"},
		"is a file":       {d + "/file", d + "/b", d + "/lib", "not a directory"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(env(tc.in, tc.trash, tc.lib))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestSimilarPrefixIsNotNested(t *testing.T) {
	d := t.TempDir()
	if _, err := Load(env(d+"/photos", d+"/photos-2del", d+"/photos library")); err != nil {
		t.Error(err)
	}
}
