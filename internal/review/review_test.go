package review

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"darkroom/internal/inbox"
	"darkroom/internal/library"
	"darkroom/internal/media"
)

// fakeViewer records what is on screen and checks files exist when closed,
// which they must because photos are closed before they are moved.
type fakeViewer struct {
	t    *testing.T
	open []string
}

func (v *fakeViewer) Open(p ...string) error { v.open = append(v.open, p...); return nil }
func (v *fakeViewer) Close(p ...string) error {
	for _, f := range p {
		if _, err := os.Stat(f); err != nil {
			v.t.Errorf("%s moved while still open", f)
		}
		v.open = slices.DeleteFunc(v.open, func(o string) bool { return o == f })
	}
	return nil
}

type rig struct {
	t    *testing.T
	root string
	m    *model
	v    *fakeViewer
}

func start(t *testing.T) *rig {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	metas := map[string]media.Meta{}
	add := func(name, date string) {
		p := filepath.Join(root, "inbox", name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(name), 0o644)
		metas[p] = media.Meta{Original: date, HasGPS: true, Lat: 40.7497, Lon: 14.4869}
	}
	os.Mkdir(root+"/2del", 0o755)
	os.Mkdir(root+"/lib", 0o755)
	add("a1.jpg", "2025:12:12 10:00:00")
	add("a2.jpg", "2025:12:12 11:00:00")
	add("b1.jpg", "2025:12:14 10:00:00")
	add("zz.jpg", "") // date unknown: uses the modified date, today
	res, err := inbox.Scan(inbox.Options{Inbox: root + "/inbox", Library: root + "/lib", Now: time.Now(), Zone: time.UTC,
		ReadMeta: func([]string) (map[string]media.Meta, error) { return metas, nil }})
	if err != nil {
		t.Fatal(err)
	}
	v := &fakeViewer{t: t}
	r := &rig{t: t, root: root, v: v}
	r.m = newModel(Options{Inbox: root + "/inbox", Trash: root + "/2del", Library: root + "/lib", Viewer: v,
		Vocabulary: library.Vocabulary{Tags: map[string]int{"historical": 3, "history": 1}, People: map[string]int{}, Albums: map[string]int{}},
		Groups:     inbox.GroupUnits(res.Units, inbox.DefaultGap)})
	r.run(r.m.Init())
	return r
}

func (r *rig) run(cmd tea.Cmd) {
	for cmd != nil {
		msg := cmd()
		switch msg.(type) {
		case viewMsg, savedMsg, undoneMsg:
			_, cmd = r.m.Update(msg)
		default: // quitting
			return
		}
	}
}

// keys presses named keys; anything else is typed as text.
func (r *rig) keys(ks ...string) {
	named := map[string]tea.KeyType{"enter": tea.KeyEnter, "tab": tea.KeyTab, "esc": tea.KeyEsc}
	for _, k := range ks {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		if t, ok := named[k]; ok {
			msg = tea.KeyMsg{Type: t}
		}
		_, cmd := r.m.Update(msg)
		r.run(cmd)
		_ = r.m.View() // must never panic
	}
}

func (r *rig) tree(dir string) string {
	var out []string
	filepath.WalkDir(filepath.Join(r.root, dir), func(p string, d os.DirEntry, err error) error {
		if d.Name() == ".photo" {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(r.root, p)
			out = append(out, rel)
		}
		return nil
	})
	return strings.Join(out, "\n")
}

func (r *rig) want(dir string, want ...string) {
	r.t.Helper()
	if got := r.tree(dir); got != strings.Join(want, "\n") {
		r.t.Errorf("%s:\n%s\nwant:\n%s\nnote: %s", dir, got, strings.Join(want, "\n"), r.m.note)
	}
}

func (r *rig) shows(want string) {
	r.t.Helper()
	if v := r.m.View(); !strings.Contains(v, want) {
		r.t.Errorf("screen does not show %q:\n%s", want, v)
	}
}

func TestReviewEvent(t *testing.T) {
	r := start(t)
	r.shows("Event 1 of 3")
	r.shows("near pompei, italy")
	if len(r.v.open) != 2 {
		t.Errorf("open: %v", r.v.open)
	}
	// Type a description, complete a tag, add a new one, person and album.
	r.keys("e", "Pompeii graffiti", "enter", "hist", "tab", "ruins", "enter", "June", "enter", "italy trip", "esc", "p")
	r.shows("new: ruins, pompei, italy")
	r.shows("2025/2025-12 italy-trip/2025-12-12_100000 pompeii graffiti")
	r.keys("enter")
	dir := "lib/2025/2025-12 italy-trip/"
	r.want("lib", dir+"2025-12-12_100000 pompeii graffiti -- historical italy pompei ruins @june.jpg",
		dir+"2025-12-12_110000 pompeii graffiti -- historical italy pompei ruins @june.jpg")
	r.shows("Event 2 of 3")
	// Repeat the same details for the next event; it joins the same album.
	r.keys("r", "enter")
	if !strings.Contains(r.tree("lib"), dir+"2025-12-14_100000 pompeii graffiti") {
		t.Error(r.tree("lib"))
	}
	// Undo twice brings everything back, details included.
	r.keys("u", "u")
	r.want("lib")
	r.shows("Event 1 of 3")
	r.shows("Pompeii graffiti")
	r.keys("q")
	r.shows("Press q again")
	r.keys("enter") // and it can be saved again
	if n := strings.Count(r.tree("lib"), "\n"); n != 1 {
		t.Errorf("after undo and save:\n%s\n%s", r.tree("lib"), r.m.note)
	}
}

func TestOneAtATime(t *testing.T) {
	r := start(t)
	r.keys("e", "shared", "esc", "o")
	r.shows("photo 1 of 2")
	r.shows("Fri 12 Dec 2025 10:00:00")
	r.keys("x")
	r.shows("Press x again")
	r.keys("x")
	r.want("2del", "2del/a1.jpg")
	r.keys("e", " view", "esc", "t", "sea", "esc", "enter")
	r.want("lib", "lib/2025/2025-12/2025-12-12_110000 shared view -- sea.jpg")
	r.shows("Event 2 of 3")

	r = start(t)
	r.keys("o", "e", "both", "esc", "g")
	r.shows("2 photos")
	r.shows("both")
	r.keys("enter")
	if n := strings.Count(r.tree("lib"), "both"); n != 2 {
		t.Error(r.tree("lib"))
	}
}

func TestUncertainDate(t *testing.T) {
	r := start(t)
	r.keys("b") // wraps to the last event
	r.shows("DATE UNCERTAIN")
	r.keys("e", "scan", "esc", "enter")
	r.want("lib")
	r.keys("d", "1998-07", "esc", "enter")
	r.want("lib", "lib/1998/1998-07/1998-07 scan.jpg")

	r = start(t)
	r.keys("b", "e", "scan", "esc", "a", "enter")
	if !strings.Contains(r.tree("lib"), "scan.jpg") {
		t.Error("accepted date was not used:", r.m.note)
	}
}

func TestMistakesAreCaught(t *testing.T) {
	r := start(t)
	r.keys("enter") // nothing typed yet
	r.want("lib")
	r.shows("Press enter again")
	r.keys("e", strings.Repeat("long ", 39), "tab", strings.Repeat("tag ", 40), "esc", "enter")
	r.want("lib")
	r.shows("over the 255-byte limit")
	r.keys("q")
	r.shows("Press q again")
	r.keys("d", "yesterday", "esc", "enter")
	r.want("lib")
}

func TestSkipAndFinish(t *testing.T) {
	r := start(t)
	r.keys("s", "s", "s")
	r.shows("Event 1 of 3")
	r.want("lib")
	r.keys("x", "x", "x", "x", "x", "x")
	r.shows("The inbox is finished")
	r.want("inbox")
	r.keys("u")
	r.shows("Event 3 of 3")
	if len(r.v.open) != 1 {
		t.Errorf("open: %v", r.v.open)
	}
}

func TestNarrowAndHostileNames(t *testing.T) {
	r := start(t)
	r.m.Update(tea.WindowSizeMsg{Width: 30, Height: 10})
	r.m.jobs[0].units[0].Items[0].Path = r.root + "/inbox/\x1b[2Jevil.jpg"
	if strings.Contains(r.m.View(), "\x1b[2J") {
		t.Error("a filename can control the terminal")
	}
}

func TestFitsSmallTerminal(t *testing.T) {
	r := start(t)
	j := r.m.jobs[0]
	for len(j.units) < 200 {
		j.units = append(j.units, j.units[0])
	}
	r.m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	r.keys("e", strings.Repeat("long ", 30), "esc", "enter")
	lines := strings.Split(strings.TrimRight(r.m.View(), "\n"), "\n")
	if len(lines) > 24 {
		t.Errorf("%d lines", len(lines))
	}
	for _, l := range lines {
		if w := ansi.StringWidth(l); w > 80 {
			t.Errorf("line is %d wide: %s", w, l)
		}
	}
	for _, want := range []string{"Event 1 of 3", "undo", "quit", "and 1"} {
		r.shows(want)
	}
}

func TestUndoWhenTheTrashWasEmptied(t *testing.T) {
	r := start(t)
	r.keys("x", "x")
	os.Remove(r.root + "/2del/a1.jpg")
	r.keys("u")
	r.shows("Event 1 of 3")
	r.shows("no longer in the trash folder")
	r.want("2del")
	r.keys("e", "beach", "esc", "enter")
	r.want("lib", "lib/2025/2025-12/2025-12-12_110000 beach.jpg")
}

func TestRetryDoesNotFileTwice(t *testing.T) {
	r := start(t)
	r.keys("o", "e", "beach", "esc")
	os.Chmod(r.root+"/2del", 0o500) // the original cannot be set aside
	r.keys("enter", "enter", "enter")
	r.want("lib", "lib/2025/2025-12/2025-12-12_100000 beach.jpg")
	os.Chmod(r.root+"/2del", 0o755)
	r.keys("enter")
	r.want("lib", "lib/2025/2025-12/2025-12-12_100000 beach.jpg")
	r.want("2del", "2del/a1.jpg")
	// After an ordinary save and undo, the photo is filed afresh.
	r.keys("e", "lunch", "esc", "enter", "u", "enter")
	r.want("lib", "lib/2025/2025-12/2025-12-12_100000 beach.jpg", "lib/2025/2025-12/2025-12-12_110000 lunch.jpg")
}

func TestFailureWhileQuittingIsKept(t *testing.T) {
	r := start(t)
	r.keys("e", "beach", "esc")
	os.Chmod(r.root+"/2del", 0o500)
	defer os.Chmod(r.root+"/2del", 0o755)
	_, save := r.m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	msg := save()
	r.keys("q")
	r.m.Update(msg)
	if r.m.failed == nil {
		t.Error("the error was dropped")
	}
}

func TestRelationshipWhileReviewing(t *testing.T) {
	r := start(t)
	people := func() string {
		data, _ := os.ReadFile(r.root + "/lib/people.txt")
		return string(data)
	}
	r.keys("e", "beach", "enter", "enter", "June: sister family, tom")
	r.shows("like june: sister family") // the hint
	r.keys("esc")
	r.shows("new: june, tom")
	r.shows("beach -- @june @tom.jpg")
	if people() != "" {
		t.Error("written before saving")
	}
	r.keys("enter")
	dir := "lib/2025/2025-12/"
	filed := []string{dir + "2025-12-12_100000 beach -- @june @tom.jpg", dir + "2025-12-12_110000 beach -- @june @tom.jpg"}
	r.want("lib", append(slices.Clone(filed), "lib/people.txt")...)
	if people() != "june: sister, family\n" {
		t.Errorf("people.txt: %q", people())
	}

	// June is known now, and later details add to the earlier ones.
	r.keys("e", "x", "enter", "enter", "ju", "tab")
	r.shows("june, ")
	r.keys("june: funny", "esc", "enter")
	if people() != "june: sister, family, funny\n" {
		t.Errorf("added: %q", people())
	}
	r.keys("u")
	if people() != "june: sister, family\n" {
		t.Errorf("first undo: %q", people())
	}

	// Photos come back even if the file was edited, which is left alone.
	os.WriteFile(r.root+"/lib/people.txt", []byte("june: twin\n"), 0o644)
	r.keys("u")
	r.want("lib", "lib/people.txt")
	r.shows("left alone")
	r.shows("Event 1 of 3")
	r.shows("June: sister family, tom")
	r.keys("enter")
	r.want("lib", append(filed, "lib/people.txt")...)
	if people() != "june: twin, sister, family\n" {
		t.Errorf("saved again: %q", people())
	}
}

func TestAliasWhileReviewing(t *testing.T) {
	r := start(t)
	r.m.o.Vocabulary.People["june"] = 1
	r.m.o.Vocabulary.Aliases = library.Aliases{"june": {"junebug", "jb-92"}}
	r.keys("e", "beach", "enter", "enter", "JB_92", "esc")
	r.shows("beach -- @june.jpg")
	if strings.Contains(r.m.View(), "new:") {
		t.Errorf("an alias is not a new person:\n%s", r.m.View())
	}
	r.keys("enter")
	r.want("lib", "lib/2025/2025-12/2025-12-12_100000 beach -- @june.jpg", "lib/2025/2025-12/2025-12-12_110000 beach -- @june.jpg")

	r.keys("e", "enter", "enter", "jb_")
	r.shows("tab: june")
	r.keys("tab")
	if got := r.m.job().f[fPeople]; got != "june, " {
		t.Errorf("completed to %q", got)
	}
}

// named starts a review of one event whose photos were named by hand. The
// library has a backup of the first two.
func named(t *testing.T) *rig {
	r := start(t)
	os.RemoveAll(r.root + "/inbox")
	for _, p := range []string{"inbox/2020-10-25 forum -- rome sunny @june.jpg", "inbox/2020-10-25 lunch -- food rome @june.jpg", "inbox/2020-10-25 view -- rome @june.jpg",
		"lib/backup/2020-10-25 forum -- rome sunny @june.jpg", "lib/backup/2020-10-25 lunch -- food rome @june.jpg"} {
		os.MkdirAll(filepath.Dir(r.root+"/"+p), 0o755)
		os.WriteFile(r.root+"/"+p, []byte(filepath.Base(p)), 0o644)
	}
	res, err := inbox.Scan(inbox.Options{Inbox: r.root + "/inbox", Library: r.root + "/lib", Now: time.Now(), Zone: time.UTC,
		ReadMeta: func([]string) (map[string]media.Meta, error) { return nil, nil }})
	if err != nil {
		t.Fatal(err)
	}
	o := r.m.o
	o.Groups = inbox.GroupUnits(res.Units, inbox.DefaultGap)
	r.m = newModel(o)
	return r
}

func (r *rig) filed() string {
	return strings.ReplaceAll(strings.Join(slices.DeleteFunc(strings.Split(r.tree("lib"), "\n"), func(p string) bool { return strings.Contains(p, "backup") }), "\n"), "lib/2020/2020-10/2020-10-25 ", "")
}

func TestPhotosNamedByHand(t *testing.T) {
	// New details for the event join what each name says.
	r := named(t)
	r.shows("each photo keeps its own")
	r.shows("rome   and each photo's own")
	r.shows("already in the library")
	r.keys("t", ", italy", "esc")
	r.shows("forum -- italy rome sunny @june.jpg")
	r.keys("enter")
	if got, want := r.filed(), "forum -- italy rome sunny @june.jpg\nlunch -- food italy rome @june.jpg\nview -- italy rome @june.jpg"; got != want {
		t.Errorf("event:\n%s", got)
	}
	if r.m.note != "Filed 3 items. Press u to undo." {
		t.Error(r.m.note)
	}
	r.keys("u") // the backup is known again, but what was typed is still new
	r.shows("Undone: 3 items")
	r.shows("forum -- italy rome sunny @june.jpg")

	// Nothing new: only the photo without a copy is filed, and it says so.
	r = named(t)
	r.keys("enter")
	if got := r.filed(); got != "view -- rome @june.jpg" || r.m.note != "Filed 1 item. Set aside 2 already in the library. Press u to undo." {
		t.Errorf("%s\n%s", got, r.m.note)
	}

	// One at a time, each starts with its own details and the shared changes.
	r = named(t)
	r.keys("t", ", italy", "esc", "o")
	r.shows("forum")
	if f := r.m.job().f; f[fDesc] != "forum" || f[fTags] != "rome, italy, sunny" || f[fPeople] != "june" {
		t.Errorf("first photo: %q", f)
	}
	r.keys("g") // and back again, without giving every photo the first one's details
	if f := r.m.job().f; f[fDesc] != "" || f[fTags] != "rome, italy" || f[fPeople] != "june" {
		t.Errorf("whole event: %q", f)
	}
	r = named(t)
	r.keys("o", "enter")
	if r.filed() != "" || !strings.Contains(r.m.note, "Nothing new filed") {
		t.Errorf("%s\n%s", r.filed(), r.m.note)
	}
	r.keys("e", " outside", "esc", "enter")
	if got := r.filed(); got != "lunch outside -- food rome @june.jpg" {
		t.Error(got)
	}
	r.keys("q")
	if strings.Contains(r.m.note, "not saved") {
		t.Error("details from a name are not unsaved typing")
	}
}
