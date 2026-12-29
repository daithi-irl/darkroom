package library

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"darkroom/internal/filename"
	"darkroom/internal/inbox"
	"darkroom/internal/media"
)

func (w *world) undo() error {
	_, err := Undo(w.root+"/lib", w.root+"/2del", "")
	return err
}

func noMeta([]string) (map[string]media.Meta, error) { return nil, nil }

func (w *world) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func TestUndoImport(t *testing.T) {
	w := newWorld(t)
	w.add("inbox/p/a.heic", "photo", noon)
	w.add("inbox/p/a.mov", "the video", noon)
	w.add("inbox/dup.heic", "photo", noon)
	before := w.files()
	w.must(w.run(Details{Album: "trip"}))
	w.must(w.undo())
	w.want(append(before, "2del/undone/2025-12-12_120000.heic=photo", "2del/undone/2025-12-12_120000.mov=the video")...)
	if _, err := os.Stat(w.root + "/lib/2025"); err == nil {
		t.Error("empty album folder was left behind")
	}
	if err := w.undo(); !errors.Is(err, ErrNothingToUndo) {
		t.Errorf("second undo: %v", err)
	}
	w.must(w.run(Details{})) // and it can be imported again
}

func TestUndoAfterTrashWasEmptied(t *testing.T) {
	w := newWorld(t)
	w.add("inbox/a.jpg", "only copy", noon)
	w.must(w.run(Details{}))
	os.Remove(w.root + "/2del/a.jpg")
	w.must(w.undo())
	w.want("inbox/a.jpg=only copy")
}

func TestUndoRefusesToLoseEdits(t *testing.T) {
	w := newWorld(t)
	w.add("inbox/a.jpg", "one", noon)
	w.must(w.run(Details{}))
	w.add("lib/2025/2025-12/2025-12-12_120000.jpg", "edited", "")
	if err := w.undo(); err == nil {
		t.Error("want an error")
	}
	w.want("inbox/a.jpg=one", "lib/2025/2025-12/2025-12-12_120000.jpg=edited")
}

func TestUndoKeepsNewFileInInbox(t *testing.T) {
	w := newWorld(t)
	w.add("inbox/a.jpg", "one", noon)
	w.must(w.run(Details{}))
	w.add("inbox/a.jpg", "another photo", noon)
	if err := w.undo(); err == nil {
		t.Error("want an error")
	}
	w.want("inbox/a.jpg=another photo", "2del/a.jpg=one", "lib/2025/2025-12/2025-12-12_120000.jpg=one")
}

func TestUndoIsNotFooledByAnotherFile(t *testing.T) {
	w := newWorld(t)
	w.add("inbox/a.jpg", "one", noon)
	w.must(w.run(Details{}))
	os.Remove(w.root + "/2del/a.jpg")
	w.add("inbox/a.jpg", "two", noon) // same name and size
	if err := w.undo(); err == nil {
		t.Error("want an error")
	}
	w.want("inbox/a.jpg=two", "lib/2025/2025-12/2025-12-12_120000.jpg=one")
	os.Remove(w.root + "/inbox/a.jpg")
	w.must(w.undo())
	w.want("inbox/a.jpg=one")
}

func TestReject(t *testing.T) {
	w := newWorld(t)
	w.add("inbox/blurry.jpg", "x", noon)
	before := w.files()
	r, err := inbox.Scan(inbox.Options{Inbox: w.root + "/inbox", Zone: time.UTC, Now: time.Now(), ReadMeta: noMeta})
	w.must(err)
	_, err = w.importer().Reject(r.Units)
	w.must(err)
	w.want("2del/blurry.jpg=x")
	w.must(w.undo())
	w.want(before...)
}

func TestUndoSaysWhatIsLost(t *testing.T) {
	w := newWorld(t)
	w.add("inbox/blurry.jpg", "x", noon)
	w.add("inbox/fine.jpg", "yy", noon)
	r, err := inbox.Scan(inbox.Options{Inbox: w.root + "/inbox", Zone: time.UTC, Now: time.Now(), ReadMeta: noMeta})
	w.must(err)
	_, err = w.importer().Reject(r.Units)
	w.must(err)
	os.Remove(w.root + "/2del/blurry.jpg")
	var lost *LostError
	if err := w.undo(); !errors.As(err, &lost) || !slices.Equal(lost.Files, []string{w.root + "/inbox/blurry.jpg"}) {
		t.Errorf("err = %v", err)
	}
	w.want("inbox/fine.jpg=yy")
	if err := w.undo(); !errors.Is(err, ErrNothingToUndo) { // so earlier work can be undone
		t.Errorf("second undo: %v", err)
	}
}

func TestRelabel(t *testing.T) {
	w := newWorld(t)
	d := "lib/2025/2025-12/"
	w.add(d+"2025-12-12_120000 a -- italia @jun.heic", "1", "")
	w.add(d+"2025-12-12_120000 a -- italia @jun.mov", "2", "")
	w.add(d+"2025-12-12_120000 a -- italy @jun.jpg", "3", "")
	w.add(d+"2025-12-13 b -- food.jpg", "4", "")
	w.add(d+"foreign.jpg", "5", "")
	before := w.files()
	merge := func(n *filename.Name) {
		for i, t := range n.Tags {
			if t == "italia" {
				n.Tags[i] = "italy"
			}
		}
	}
	plan, err := PlanRelabel(w.root+"/lib", true, nil, merge, nil)
	w.must(err)
	w.want(before...) // planning changes nothing
	_, err = Relabel(w.root+"/lib", plan, nil)
	w.must(err)
	after := []string{
		d + "2025-12-12_120000-2 a -- italy @jun.heic=1", d + "2025-12-12_120000-2 a -- italy @jun.mov=2",
		d + "2025-12-12_120000 a -- italy @jun.jpg=3", d + "2025-12-13 b -- food.jpg=4", d + "foreign.jpg=5"}
	w.want(after...)

	v, err := LoadVocabulary(w.root + "/lib")
	w.must(err)
	if v.Tags["italy"] != 2 || v.People["jun"] != 2 || v.Tags["food"] != 1 || len(v.Tags) != 2 {
		t.Errorf("vocabulary = %+v", v)
	}

	// Choosing one half of a Live Photo changes both.
	plan, err = PlanRelabel(w.root+"/lib", false, []string{w.root + "/" + d + "2025-12-12_120000-2 a -- italy @jun.mov"}, func(n *filename.Name) { n.Description = "b" }, nil)
	w.must(err)
	if len(plan) != 2 {
		t.Errorf("plan = %v", plan)
	}
	w.must(w.undo())
	w.want(before...)

	// Choosing nothing changes nothing.
	if plan, err = PlanRelabel(w.root+"/lib", false, nil, merge, nil); err != nil || len(plan) != 0 {
		t.Errorf("plan = %v, %v", plan, err)
	}
}

// Stopping between the halves of a Live Photo must not split it.
func TestInterruptedRelabelKeepsPairs(t *testing.T) {
	d := "lib/2025/2025-12/"
	tag := func(n *filename.Name) {
		if !slices.Contains(n.Tags, "sea") {
			n.Tags = append(n.Tags, "sea")
		}
	}
	for _, logged := range []bool{true, false} {
		w := newWorld(t)
		w.add(d+"2025-12-12_120000 a.heic", "1", "")
		w.add(d+"2025-12-12_120000 a.mov", "2", "")
		w.add(d+"2025-12-12_120000-2 a.jpg", "another photo", "")
		before := w.files()
		plan, err := PlanRelabel(w.root+"/lib", true, nil, tag, nil)
		w.must(err)
		i := slices.IndexFunc(plan, func(r Rename) bool { return strings.HasSuffix(r.From, "a.heic") })
		_, err = Relabel(w.root+"/lib", plan[i:i+1], nil)
		w.must(err)
		if !logged { // stopped after logging the rename but before doing it
			w.must(os.Rename(plan[i].To, plan[i].From))
		}
		plan, err = PlanRelabel(w.root+"/lib", true, nil, tag, nil)
		w.must(err)
		_, err = Relabel(w.root+"/lib", plan, nil)
		w.must(err)
		w.want(d+"2025-12-12_120000 a -- sea.heic=1", d+"2025-12-12_120000 a -- sea.mov=2", d+"2025-12-12_120000-2 a -- sea.jpg=another photo")
		w.must(w.undo())
		w.must(w.undo())
		w.want(before...)
	}
}

func TestWords(t *testing.T) {
	d := t.TempDir()
	if err := EditWords(d, Tags, []string{"b", "a", "b"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := EditWords(d, Tags, []string{"c"}, []string{"a"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := readWords(d, Tags); !slices.Equal(got, []string{"b", "c"}) {
		t.Errorf("words = %v", got)
	}
}

// A journal line cut short by a crash must not hide or spoil the others.
func TestJournalSurvivesCrash(t *testing.T) {
	w := newWorld(t)
	w.add("inbox/a.jpg", "one", noon)
	w.must(w.run(Details{}))
	f, _ := os.OpenFile(w.root+"/lib/.photo/journal.jsonl", os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"time":"2026`)
	f.Close()
	w.add("inbox/b.jpg", "two", noon)
	w.must(w.run(Details{}))
	if h, err := History(w.root + "/lib"); err != nil || len(h) != 2 {
		t.Errorf("history = %v, %v", h, err)
	}
}
