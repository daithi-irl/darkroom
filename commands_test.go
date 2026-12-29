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

	l.must("people", "set", "june", "sister", "family")

	commands := [][]string{{"search", "--relation", "family"}, {"tags", "list"}, {"people", "list"}, {"albums"}, {"search"}, {"search", "pompeii"}}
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

func (l *lab) people() string {
	data, _ := os.ReadFile(l.dir + "/lib/people.txt")
	return string(data)
}

func (l *lab) write(name, text string) {
	if err := os.WriteFile(filepath.Join(l.dir, name), []byte(text), 0o644); err != nil {
		l.t.Fatal(err)
	}
}

func TestRelationships(t *testing.T) {
	l := newLab(t)
	l.photo("lib/2020/2020 beach -- @june.jpg", 1)
	l.photo("lib/2020/2020 lunch -- @mary-smith @tom.jpg", 2)
	l.photo("lib/2020/2020 view.jpg", 3)
	l.write("lib/people.txt", "\ufeff# My people\r\nMary Smith: Friend, best friend\r\n\n???: x\n@tom:cousin,family")

	out := l.must("people", "set", "June", "sister, family")
	if out != "june: sister, family\n" {
		t.Errorf("set: %q", out)
	}
	// Lines about other people stay exactly as they were typed.
	if got := l.people(); got != "\ufeff# My people\r\nMary Smith: Friend, best friend\r\n\n???: x\n@tom:cousin,family\njune: sister, family\n" {
		t.Errorf("file: %q", got)
	}
	out = l.must("people", "list")
	for _, want := range []string{"Ignored people.txt line 4", "1  june        sister, family\n", "1  mary-smith  friend, best-friend\n", "1  tom         cousin, family\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("list lacks %q:\n%s", want, out)
		}
	}
	for _, tc := range []struct{ args, want string }{
		{"--relation family", "beach lunch"},
		{"--relation Sister", "beach"},
		{"--relation friend --relation cousin", "lunch"}, // both must be in the photo
		{"--relation sister --relation cousin", ""},
		{"--relation family --person tom", "lunch"},
	} {
		out := l.must(append([]string{"search"}, strings.Fields(tc.args)...)...)
		var got []string
		for _, w := range []string{"beach", "lunch", "view"} {
			if strings.Contains(out, w) {
				got = append(got, w)
			}
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("%s found %v, want %s", tc.args, got, tc.want)
		}
	}
	if _, err := l.run("search", "--relation", "boss"); err == nil || !strings.Contains(err.Error(), "best-friend, cousin") {
		t.Errorf("unknown relationship: %v", err)
	}
	if out := l.must("people", "set", "jnue", "sister"); !strings.Contains(out, "not on any photo") {
		t.Errorf("typing mistake: %q", out)
	}
	for _, args := range [][]string{{"people", "set", "june"}, {"people", "set", "june", "x", "--clear"}, {"tags", "set", "june", "x"}} {
		if _, err := l.run(args...); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
	l.must("people", "set", "june", "--clear")
	if strings.Contains(l.people(), "june") {
		t.Errorf("not cleared: %q", l.people())
	}
}

func TestRelationshipsFollowPeople(t *testing.T) {
	l := newLab(t)
	l.photo("lib/2020/2020 beach -- @june.jpg", 1)
	l.photo("lib/2020/2020 lunch -- @jun.jpg", 2)
	start := "june: sister, family\n# note\njun: family, funny\n"
	l.write("lib/people.txt", start)
	names := l.library()
	for _, tc := range []struct{ args, want string }{
		{"rename june june-smith", "june-smith: sister, family\n# note\njun: family, funny\n"},
		{"merge jun june", "june: sister, family, funny\n# note\n"},
		{"remove jun", "june: sister, family\n# note\n"},
	} {
		l.must(append([]string{"people"}, append(strings.Fields(tc.args), "-y")...)...)
		if got := l.people(); got != tc.want {
			t.Errorf("%s: %q", tc.args, got)
		}
		l.must("undo", "-y") // the photos and the file, in one step
		if l.people() != start || l.library() != names {
			t.Errorf("undoing %s: %q, %s", tc.args, l.people(), l.library())
		}
	}

	// Someone on no photo can be renamed too.
	l.must("people", "set", "bob", "uncle")
	l.must("people", "rename", "bob", "rob", "-y")
	if !strings.Contains(l.people(), "\nrob: uncle\n") {
		t.Errorf("rename without photos: %q", l.people())
	}
	if out := l.must("undo", "--list"); strings.Count(out, "changed people.txt") != 2 {
		t.Error(out)
	}
	l.must("undo", "-y")
	l.must("undo", "-y")

	// Undo never throws away what was typed since, but does the rest.
	l.must("people", "rename", "june", "june-smith", "-y")
	l.write("lib/people.txt", "june-smith: twin\n")
	if _, err := l.run("undo", "-y"); err == nil || !strings.Contains(err.Error(), "left alone") {
		t.Errorf("undo over an edit: %v", err)
	}
	if l.people() != "june-smith: twin\n" || l.library() != names {
		t.Errorf("after undo: %q, %s", l.people(), l.library())
	}

	// Undoing the change that made the file takes it away.
	os.Remove(l.dir + "/lib/people.txt")
	l.must("people", "set", "june", "sister")
	l.must("undo", "-y")
	if _, err := os.Stat(l.dir + "/lib/people.txt"); !os.IsNotExist(err) {
		t.Errorf("people.txt: %v", err)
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

func TestRelationshipWhenAddingPeople(t *testing.T) {
	l := newLab(t)
	if out := l.must("people", "add", "June", "tom", "--relation", "family", "--relation", "best friend"); out != "Added: june (family, best-friend)\nAdded: tom (family, best-friend)\n" {
		t.Errorf("add: %q", out)
	}
	if out := l.must("people", "add", "june: sister", "bob"); out != "Added: june (family, best-friend, sister)\nAdded: bob\n" {
		t.Errorf("add more: %q", out)
	}
	if out := l.must("people", "list"); strings.Count(out, "\n") != 3 || !strings.Contains(out, "0  bob\n") {
		t.Error(out)
	}
	l.must("undo", "-y")
	if got := l.people(); got != "june: family, best-friend\ntom: family, best-friend\n" {
		t.Errorf("after undo: %q", got)
	}
	if _, err := l.run("tags", "add", "x", "--relation", "y"); err == nil {
		t.Error("tags cannot have relationships")
	}

	l.photo("inbox/a.jpg", 1)
	args := []string{"import", l.dir + "/inbox", "--date", "2020", "--desc", "beach", "--person", "mary smith: friend"}
	l.must(append(args, "--dry-run")...)
	if strings.Contains(l.people(), "mary") {
		t.Error("a dry run changed people.txt")
	}
	l.must(args...)
	l.must("edit", l.dir+"/lib/2020/2020 beach -- @mary-smith.jpg", "--person", "june: twin", "-y")
	if got := l.library(); got != "2020 beach -- @june @mary-smith.jpg | people.txt" {
		t.Error(got)
	}
	if got := l.people(); got != "june: family, best-friend, twin\ntom: family, best-friend\nmary-smith: friend\n" {
		t.Errorf("after import and edit: %q", got)
	}
	l.must("undo", "-y")
	l.must("undo", "-y")
	if got := l.people(); strings.Contains(got, "mary") || strings.Contains(got, "twin") || l.library() != "people.txt" {
		t.Errorf("after undoing both: %q, %s", got, l.library())
	}
}

func TestSearchForUnknownPeople(t *testing.T) {
	l := newLab(t)
	if out := l.must("search", "beach"); out != "No matches.\n" { // nothing filed yet
		t.Errorf("empty library: %q", out)
	}
	if _, err := l.run("search", "--relation", "family"); err == nil || !strings.Contains(err.Error(), "no relationships are set") {
		t.Errorf("no people.txt: %v", err)
	}
	l.photo("lib/2020/2020 beach -- sea @june-smith.jpg", 1)
	l.photo("lib/2020/2020 lunch -- @mary.jpg", 2)
	l.write("lib/people.txt", "june-smith: sister\ntom: cousin\n")

	for _, tc := range []struct{ args, want string }{
		{"--person june", "no person called june. Did you mean: june-smith?"},
		{"--person mray", "Did you mean: mary?"},
		{"--person zebedee", "no person called zebedee; darkroom people list"},
		{"--person mary --person zebedee", "no person called zebedee"},
		{"--relation siter", "Did you mean: sister?"},
		{"--relation boss", "you have: cousin, sister"},
	} {
		l.must("search", "beach")
		_, err := l.run(append([]string{"search"}, strings.Fields(tc.args)...)...)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", tc.args, err)
		}
		// The failed search must not leave the earlier results in use.
		if _, err := l.run("edit", "all", "--tag", "oops", "-y"); err == nil || !strings.Contains(err.Error(), "found nothing") {
			t.Errorf("edit all after %s: %v", tc.args, err)
		}
	}
	for _, tc := range []struct{ args, want string }{
		{"--person mary", "lunch"}, // on a photo, though not in people.txt
		{"--person tom", "No matches.\ntom is not on any photo yet.\n"},
		{"--relation cousin", "No matches.\nNobody with the relationship cousin is on any photo yet (tom).\n"},
		{"--relation sister --person mary", "No matches.\n"}, // both on photos, never together
	} {
		if out := l.must(append([]string{"search"}, strings.Fields(tc.args)...)...); !strings.Contains(out, tc.want) || strings.Contains(out, "yet") != strings.Contains(tc.want, "yet") {
			t.Errorf("%s: %q", tc.args, out)
		}
	}
}

func TestDistance(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{{"", "", 0}, {"", "abc", 3}, {"june", "june", 0}, {"june", "jane", 1}, {"siter", "sister", 1}, {"mray", "mary", 2}, {"zoé", "zoe", 1}, {"kitten", "sitting", 3}} {
		if got := distance(tc.a, tc.b); got != tc.want || distance(tc.b, tc.a) != got {
			t.Errorf("distance(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestAliases(t *testing.T) {
	l := newLab(t)
	l.photo("lib/2020/2020 beach -- @june.jpg", 1)
	l.photo("lib/2020/2020 lunch -- @tom.jpg", 2)
	l.photo("lib/2020/2020 party -- @jo.jpg", 3)
	l.write("lib/people.txt", "# note\njune: friend\ntom\n")

	if out := l.must("people", "alias", "June", "JuneBug", "jb_92"); out != "june: also junebug, jb-92\n" {
		t.Errorf("alias: %q", out)
	}
	if got := l.people(); got != "# note\njune (junebug, jb-92): friend\ntom\n" {
		t.Errorf("file: %q", got)
	}
	if out := l.must("people", "list"); !strings.Contains(out, "1  june  friend  (also junebug, jb-92)\n") {
		t.Error(out)
	}
	for _, tc := range []struct{ args, want string }{
		{"--person june", "beach"},
		{"--person JuneBug", "beach"},
		{"--person @jb_92", "beach"},
		{"--person tom", "lunch"},
		{"--relation friend", "beach"},
		{"junebug", "beach"}, // plain words too
		{"jb_92", "beach"},
		{"beach junebug", "beach"},
		{"lunch junebug", ""},
	} {
		out := l.must(append([]string{"search"}, strings.Fields(tc.args)...)...)
		var got []string
		for _, w := range []string{"beach", "lunch", "party"} {
			if strings.Contains(out, w) {
				got = append(got, w)
			}
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("%s found %v, want %s", tc.args, got, tc.want)
		}
	}
	if _, err := l.run("search", "--person", "junebgu"); err == nil || !strings.Contains(err.Error(), "Did you mean: junebug?") {
		t.Errorf("typing mistake: %v", err)
	}

	// Other changes to a person keep their aliases, and the reverse.
	l.must("people", "set", "junebug", "cousin")
	if got := l.people(); !strings.Contains(got, "\njune (junebug, jb-92): cousin\n") {
		t.Errorf("set: %q", got)
	}
	l.must("people", "add", "jb_92: family")
	l.must("people", "set", "june", "--clear")
	if got := l.people(); !strings.Contains(got, "\njune (junebug, jb-92)\n") {
		t.Errorf("clear: %q", got)
	}

	// Each alias has one meaning.
	for args, want := range map[string]string{
		"alias tom junebug":          "already an alias of june",
		"alias june jo":              "people merge jo june",
		"alias june june":            "already their name",
		"alias tom junebug --remove": "no alias",
		"rename junebug x":           "alias of june",
		"rename tom junebug":         "alias of june",
		"merge tom junebug":          "alias of june",
		"remove junebug":             "alias of june",
	} {
		before := l.people()
		if _, err := l.run(append([]string{"people"}, strings.Fields(args)...)...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", args, err)
		}
		if l.people() != before {
			t.Errorf("%s changed the file", args)
		}
	}
	if _, err := l.run("tags", "alias", "x", "y"); err == nil {
		t.Error("tags cannot have aliases")
	}

	// Aliases follow a rename or merge, and undo brings them back.
	start, names := l.people(), l.library()
	l.must("people", "rename", "june", "junebug", "-y")
	if got := l.people(); !strings.Contains(got, "\njunebug (jb-92)\n") {
		t.Errorf("rename to an alias: %q", got)
	}
	l.must("undo", "-y")
	l.must("people", "merge", "june", "tom", "-y")
	if got := l.people(); got != "# note\ntom (junebug, jb-92)\n" {
		t.Errorf("merge: %q", got)
	}
	l.must("undo", "-y")
	if l.people() != start || l.library() != names {
		t.Errorf("after undo: %q, %s", l.people(), l.library())
	}

	// Photos get the person's own name, whichever is typed.
	l.photo("inbox/a.jpg", 9)
	l.must("import", l.dir+"/inbox", "--date", "2021", "--desc", "sea", "--person", "junebug", "--person", "june")
	l.must("edit", l.dir+"/lib/2020/2020 lunch -- @tom.jpg", "--person", "jb_92", "-y")
	if got := l.library(); !strings.Contains(got, "2021 sea -- @june.jpg") || !strings.Contains(got, "2020 lunch -- @june @tom.jpg") {
		t.Error(got)
	}
	l.must("edit", l.dir+"/lib/2020/2020 lunch -- @june @tom.jpg", "--unperson", "junebug", "-y")
	if got := l.library(); !strings.Contains(got, "2020 lunch -- @tom.jpg") {
		t.Error(got)
	}

	if out := l.must("people", "alias", "june", "junebug", "JB_92", "--remove"); out != "june: no aliases\n" {
		t.Errorf("remove: %q", out)
	}
	if _, err := l.run("search", "--person", "junebug"); err == nil {
		t.Error("a removed alias still works")
	}
}

// People edit the file by hand, so it may say odd things.
func TestAliasesTypedIntoTheFile(t *testing.T) {
	l := newLab(t)
	l.photo("lib/2020/2020 beach -- @alex.jpg", 1)
	l.photo("lib/2020/2020 lunch -- @sam.jpg", 2)
	l.photo("lib/2020/2020 party -- @xx-sam-xx.jpg", 3) // renamed by hand
	l.photo("lib/2020/2020 view -- @mary-(work).jpg", 4)
	l.write("lib/people.txt", "Alex (Foo Bar, , @same): friend\nsam (xx_sam_xx, same)\nmary-(work): boss\n")
	for _, tc := range []struct{ person, want string }{
		{"foo_bar", "beach"},
		{"same", "beach lunch party"}, // both have it
		{"sam", "lunch party"},
		{"xx_sam_xx", "lunch party"},
		{"mary-(work)", "view"},
	} {
		out := l.must("search", "--person", tc.person)
		var got []string
		for _, w := range []string{"beach", "lunch", "party", "view"} {
			if strings.Contains(out, w) {
				got = append(got, w)
			}
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("%s found %v, want %s", tc.person, got, tc.want)
		}
	}
	l.must("people", "set", "mary-(work)", "friend")
	if got := l.people(); !strings.HasSuffix(got, "\nmary-(work): friend\n") {
		t.Errorf("brackets in a name: %q", got)
	}
}

func TestEditDateAndAlbum(t *testing.T) {
	l := newLab(t)
	l.photo("lib/2025/2025-12/2025-12-12_100000 a -- sea.jpg", 1)
	l.photo("lib/2025/2025-12/2025-12-12_110000 b.jpg", 2)
	l.photo("lib/2025/2025-12/2025-12-12_110000 b.mov", 3) // a Live Photo
	l.photo("lib/2024/2024-05 paris/2024-05-01 c.jpg", 4)
	l.photo("lib/mine/2024-05-02 d.jpg", 5)
	tree := func() string {
		var out []string
		filepath.WalkDir(l.dir+"/lib", func(p string, d fs.DirEntry, err error) error {
			if d.Name() == ".photo" {
				return fs.SkipDir
			}
			if rel, _ := filepath.Rel(l.dir+"/lib", p); rel != "." && (!d.IsDir() || d.Name() == "paris") {
				out = append(out, rel)
			}
			return nil
		})
		return strings.Join(out, "\n")
	}
	start := tree()
	for _, tc := range []struct {
		search string
		args   []string
		gone   string // folder that is left empty
		want   []string
	}{
		{"a", []string{"--date", "1998-07"}, "", []string{"1998/1998-07/1998-07 a -- sea.jpg"}},
		{"b", []string{"--date", "2025-12-13"}, "", []string{"2025/2025-12/2025-12-13 b.jpg", "2025/2025-12/2025-12-13 b.mov"}},
		{"c", []string{"--date", "2024-06"}, "", []string{"2024/2024-05 paris/2024-06 c.jpg"}}, // stays in its album
		{"d", []string{"--date", "2023"}, "", []string{"mine/2023 d.jpg"}},                     // and in the user's own folder
		{"b", []string{"--album", "Italy Trip"}, "", []string{"2025/2025-12 italy-trip/2025-12-12_110000 b.jpg", "2025/2025-12 italy-trip/2025-12-12_110000 b.mov"}},
		{"c", []string{"--album", ""}, "2024/2024-05 paris", []string{"2024/2024-05/2024-05-01 c.jpg"}},
		{"d", []string{"--album", "paris"}, "mine", []string{"2024/2024-05 paris/2024-05-02 d.jpg"}}, // the same album
		{"a", []string{"--album", ""}, "", nil},
		{"d", []string{"--album", ""}, "", nil}, // not in an album
		{"a", []string{"--date", "2024-05-03", "--album", "paris", "--desc", "x", "--tag", "y"}, "", []string{"2024/2024-05 paris/2024-05-03 x -- sea y.jpg"}},
		{"sea", []string{"--date", "2025-12-12_100000"}, "", nil},
	} {
		l.must("search", tc.search)
		out := l.must(append([]string{"edit", "all", "-y"}, tc.args...)...)
		got := tree()
		for _, w := range tc.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s %q lacks %s:\n%s", tc.search, tc.args, w, got)
			}
			if !strings.Contains(out, filepath.Base(w)) {
				t.Errorf("%s was not shown:\n%s", w, out)
			}
		}
		if strings.Count(got, "\n") != strings.Count(start, "\n") {
			t.Errorf("%s %q changed how many photos there are:\n%s", tc.search, tc.args, got)
		}
		if _, err := os.Stat(l.dir + "/lib/" + tc.gone); tc.gone != "" && err == nil {
			t.Errorf("%s was left behind, empty", tc.gone)
		}
		if tc.want == nil {
			if got != start || !strings.Contains(out, "No photos need to change") {
				t.Errorf("%s %q changed something:\n%s", tc.search, tc.args, out)
			}
			continue
		}
		l.must("undo", "-y")
		if got := tree(); got != start {
			t.Errorf("undoing %s %q:\n%s", tc.search, tc.args, got)
		}
	}

	// Photos given one date keep their order and never replace each other.
	l.must("search", "--from", "2025")
	l.must("edit", "all", "--date", "2020", "-y")
	if got := tree(); !strings.Contains(got, "2020/2020 a -- sea.jpg") || !strings.Contains(got, "2020/2020 b.jpg") || !strings.Contains(got, "2020/2020 b.mov") {
		t.Error(got)
	}
	l.must("search", "--from", "2020", "--to", "2020")
	l.must("edit", "all", "--desc", "same", "--untag", "sea", "-y")
	if got := tree(); !strings.Contains(got, "2020/2020 same.jpg") || !strings.Contains(got, "2020/2020-002 same.jpg") || !strings.Contains(got, "2020/2020-002 same.mov") {
		t.Error(got)
	}

	l.must("search", "c")
	before := tree()
	for _, args := range [][]string{{"--date", "yesterday"}, {"--date", ""}, {"--date", "2025-02-30"}, {"--album", "???"}} {
		if _, err := l.run(append([]string{"edit", "1", "-y"}, args...)...); err == nil || tree() != before {
			t.Errorf("%q: %v", args, err)
		}
	}
}

func TestTagsOnPeople(t *testing.T) {
	l := newLab(t)
	l.photo("lib/2020/2020 beach -- sea @june.jpg", 1)
	l.photo("lib/2020/2020 lunch -- food @tom.jpg", 2)
	l.photo("lib/2020/2020 party -- hiker @mary @tom.jpg", 3)
	if _, err := l.run("search", "--person-tag", "hiker"); err == nil || !strings.Contains(err.Error(), "people tag --help") {
		t.Errorf("no tags yet: %v", err)
	}
	l.write("lib/people.txt", "# note -- keep\njune (jb): friend\nTom--boy -- X\ntom -- Hiker , board games\nzed: uncle --\n")
	if out := l.must("people", "tag", "JB", "hiker", "Board Games,dublin"); out != "june: tagged hiker, board-games, dublin\n" {
		t.Errorf("tag: %q", out)
	}
	if got := l.people(); got != "# note -- keep\njune (jb): friend -- hiker, board-games, dublin\nTom--boy -- X\ntom -- Hiker , board games\nzed: uncle --\n" {
		t.Errorf("file: %q", got)
	}
	out := l.must("people", "list")
	for _, want := range []string{"1  june     friend  (also jb)  -- hiker, board-games, dublin\n", "0  tom-boy  -- x\n", "2  tom  -- hiker, board-games\n", "0  zed      uncle\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("list lacks %q:\n%s", want, out)
		}
	}
	for _, tc := range []struct{ args, want string }{
		{"--person-tag dublin", "beach"},
		{"--person-tag Hiker", "beach lunch party"},
		{"--tag dublin", "beach"}, // people and photos share tags
		{"--tag hiker", "beach lunch party"},
		{"--tag hiker --tag food", "lunch"},
		{"dublin", "beach"}, // plain words too
		{"--person-tag hiker --tag food", "lunch"},
		{"--person-tag hiker --relation friend", "beach"},
		{"--person-tag dublin --person tom", ""},
	} {
		out := l.must(append([]string{"search"}, strings.Fields(tc.args)...)...)
		var got []string
		for _, w := range []string{"beach", "lunch", "party"} {
			if strings.Contains(out, w) {
				got = append(got, w)
			}
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("%s found %v, want %s", tc.args, got, tc.want)
		}
	}
	if out := l.must("search", "--person-tag", "x"); !strings.Contains(out, "Nobody with the tag x is on any photo yet (tom-boy).") {
		t.Error(out)
	}
	if _, err := l.run("search", "--person-tag", "hikr"); err == nil || !strings.Contains(err.Error(), "nobody has the tag hikr. Did you mean: hiker?") {
		t.Errorf("typing mistake: %v", err)
	}

	// Everything else said about a person is kept, whichever part changes.
	l.must("people", "set", "june", "cousin")
	l.must("people", "alias", "june", "bug")
	l.must("people", "add", "june: twin")
	l.must("people", "tag", "june", "dublin", "--remove")
	if got := l.people(); !strings.Contains(got, "\njune (jb, bug): cousin, twin -- hiker, board-games\n") {
		t.Errorf("after other changes: %q", got)
	}
	start := l.people()
	l.must("people", "merge", "june", "tom", "-y")
	if got := l.people(); !strings.Contains(got, "\ntom (jb, bug): cousin, twin -- hiker, board-games\n") || strings.Contains(got, "june") {
		t.Errorf("merge: %q", got)
	}
	l.must("undo", "-y")
	if l.people() != start {
		t.Errorf("after undo: %q", l.people())
	}
	for _, args := range [][]string{{"tag", "june"}, {"tag", "june", " "}, {"tag", "june", "nope", "--remove"}} {
		if _, err := l.run(append([]string{"people"}, args...)...); err == nil || l.people() != start {
			t.Errorf("%q: %v", args, err)
		}
	}
	if out := l.must("people", "tag", "tom", "hiker", "board games", "--remove"); out != "tom: no tags\n" {
		t.Errorf("remove: %q", out)
	}
}

func TestTagsAreShared(t *testing.T) {
	l := newLab(t)
	l.photo("lib/2020/2020 beach -- hiker sea @june.jpg", 1)
	l.photo("lib/2020/2020 lunch -- @tom.jpg", 2)
	start := "june: friend -- hiker, dublin\ntom -- hiking, hiker\n"
	l.write("lib/people.txt", start)
	names := l.library()
	if out := l.must("tags", "list"); out != "     0  dublin  (people: june)\n     1  hiker  (people: june, tom)\n     0  hiking  (people: tom)\n     1  sea\n" {
		t.Errorf("list: %q", out)
	}
	if _, err := l.run("tags", "rename", "sea", "dublin", "-y"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("rename to a tag only people have: %v", err)
	}
	for _, tc := range []struct{ args, people, photo string }{
		{"rename hiker walker", "june: friend -- walker, dublin\ntom -- hiking, walker\n", "beach -- sea walker @june"},
		{"merge hiking hiker", "june: friend -- hiker, dublin\ntom -- hiker\n", "beach -- hiker sea @june"},
		{"merge hiker hiking", "june: friend -- hiking, dublin\ntom -- hiking\n", "beach -- hiking sea @june"},
		{"remove hiker", "june: friend -- dublin\ntom -- hiking\n", "beach -- sea @june"},
		{"rename dublin cork", "june: friend -- hiker, cork\ntom -- hiking, hiker\n", "beach -- hiker sea @june"}, // on no photo
	} {
		out := l.must(append([]string{"tags"}, append(strings.Fields(tc.args), "-y")...)...)
		if l.people() != tc.people || !strings.Contains(l.library(), tc.photo) {
			t.Errorf("%s: %q, %s", tc.args, l.people(), l.library())
		}
		if !strings.Contains(out, "Also changes these people: ") {
			t.Errorf("%s did not mention people:\n%s", tc.args, out)
		}
		l.must("undo", "-y")
		if l.people() != start || l.library() != names {
			t.Errorf("undoing %s: %q, %s", tc.args, l.people(), l.library())
		}
	}
	// Asking first, with no answer, changes neither.
	l.must("tags", "remove", "hiker")
	if l.people() != start || l.library() != names {
		t.Error("changed without a yes")
	}
}
