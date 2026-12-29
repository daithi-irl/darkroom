// Package review is the full-screen interface for going through the inbox.
package review

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"darkroom/internal/filename"
	"darkroom/internal/inbox"
	"darkroom/internal/library"
	"darkroom/internal/media"
	"darkroom/internal/place"
	"darkroom/internal/viewer"
)

const (
	maxPhotos = 40 // most photos opened at once for an event
	maxVideos = 4
)

// Options configures a review.
type Options struct {
	Inbox, Trash, Library string
	Viewer                viewer.Viewer // nil to not open anything
	Vocabulary            library.Vocabulary
	Groups                []*inbox.Group
}

// job is what is on screen at one time: an event, or one photo from it.
type job struct {
	units     []*inbox.Unit
	f         fields
	known     library.Known // from the photos' names; what f started as
	differ    [nFields]bool // the names say more, not the same for each photo
	accept    bool          // weak dates confirmed
	uncertain bool
	event     int // number shown to the user
	single    bool
	touched   bool // typed into since last saved
	done      bool
}

// know reads what the photos' own names say.
func (j *job) know() {
	j.known, j.differ = library.Common(j.units), [nFields]bool{}
	for _, u := range j.units {
		k := library.KnownOf(u)
		j.differ[fDesc] = j.differ[fDesc] || k.Description != j.known.Description
		j.differ[fTags] = j.differ[fTags] || len(k.Tags) > len(j.known.Tags)
		j.differ[fPeople] = j.differ[fPeople] || len(k.People) > len(j.known.People)
	}
}

type saved struct {
	job      *job
	units    []*inbox.Unit
	already  int // of units, how many the library had
	batch    string
	rejected bool
}

type model struct {
	o      Options
	scr    *screen
	jobs   []*job
	cur    int
	events int
	inputs [nFields]input
	edit   bool
	focus  int
	last   *fields // of the latest save, for "repeat"
	undo   []saved

	note    string // one-line message
	bad     bool   // the message is a problem
	again   string // key that must be pressed twice
	busy    string // what is being done, or ""
	stop    *atomic.Bool
	leaving bool
	failed  error // what went wrong while leaving, for after the screen closes
	w, h    int
	name    string // preview of the new name
	send    func(tea.Msg)
}

type (
	viewMsg     struct{ err error }
	progressMsg struct{ done, total int }
	savedMsg    struct {
		job      *job
		total    int
		done     int
		already  int // of done, how many the library had
		batch    string
		rejected bool
		err      error
	}
	undoneMsg struct {
		s   saved
		err error
	}
)

// Run shows the interface until the user quits, and returns how many photos
// were filed, were in the library already, and were rejected.
func Run(o Options) (filed, already, rejected int, err error) {
	m := newModel(o)
	p := tea.NewProgram(m, tea.WithAltScreen())
	m.send = p.Send
	end, err := p.Run()
	if fm, ok := end.(*model); ok {
		for _, s := range fm.undo {
			if s.rejected {
				rejected += len(s.units)
			} else {
				filed += len(s.units) - s.already
				already += s.already
			}
		}
	}
	return filed, already, rejected, errors.Join(err, m.failed, m.scr.clear())
}

func newModel(o Options) *model {
	m := &model{o: o, scr: &screen{v: o.Viewer}, events: len(o.Groups), stop: &atomic.Bool{}, w: 100, h: 40, send: func(tea.Msg) {}}
	for i, g := range o.Groups {
		j := &job{units: g.Units, uncertain: g.Uncertain, event: i + 1, single: len(g.Units) == 1}
		j.know()
		j.f = known(j.known)
		m.jobs = append(m.jobs, j)
	}
	m.load()
	return m
}

func (m *model) job() *job {
	if m.cur < 0 || m.cur >= len(m.jobs) || m.jobs[m.cur].done {
		return nil
	}
	return m.jobs[m.cur]
}

// load fills the inputs from the current job.
func (m *model) load() {
	m.edit, m.again = false, ""
	if j := m.job(); j != nil {
		for i := range m.inputs {
			m.inputs[i].SetValue(j.f[i])
		}
	}
	m.refresh()
}

// refresh works out the name the first photo would get.
func (m *model) refresh() {
	m.name = ""
	j := m.job()
	if j == nil {
		return
	}
	d, _, err := j.f.details(true, m.o.Vocabulary.Aliases)
	d.Shown = j.known
	if err == nil {
		var plan []library.Entry
		if plan, err = library.Plan(m.o.Library, j.units[:1], d); err == nil {
			if plan[0].Already() {
				filed, _ := filepath.Rel(m.o.Library, plan[0].Filed)
				m.name = "already in the library with these details; change one to file it again, or save to just set the original aside. The copy is " + filed
				return
			}
			for _, dst := range plan[0].Dst {
				if dst != "" {
					m.name = strings.TrimPrefix(strings.TrimPrefix(dst, m.o.Library), "/")
					break
				}
			}
			return
		}
	}
	m.name = "! " + err.Error()
}

func (m *model) say(format string, a ...any) { m.note, m.bad = fmt.Sprintf(format, a...), false }
func (m *model) warn(err error)              { m.note, m.bad = err.Error(), true }

// open shows the current job's photos, replacing the previous ones.
func (m *model) open() tea.Cmd {
	j := m.job()
	if m.scr.v == nil {
		return nil
	}
	var photos, videos []string
	if j != nil {
		photos, videos = mains(j.units)
	}
	if len(photos) == 0 && len(videos) > 0 {
		photos = videos[:1]
	}
	photos = photos[:min(len(photos), maxPhotos)]
	seq := m.scr.next()
	return func() tea.Msg { return viewMsg{m.scr.show(seq, photos, false)} }
}

// mains returns the main file of each unit, by kind.
func mains(units []*inbox.Unit) (photos, videos []string) {
	for _, u := range units {
		if u.Items[0].Kind == media.Video {
			videos = append(videos, u.Items[0].Path)
		} else {
			photos = append(photos, u.Items[0].Path)
		}
	}
	return photos, videos
}

func (m *model) Init() tea.Cmd { return m.open() }

// move goes to the next unfinished job in a direction, wrapping round.
func (m *model) move(step int) tea.Cmd {
	n := len(m.jobs)
	for i := 1; i <= n; i++ {
		k := ((m.cur+step*i)%n + n) % n
		if !m.jobs[k].done {
			if (step > 0 && k <= m.cur) && m.note == "" {
				m.say("Back at the start: these were skipped earlier.")
			}
			m.cur = k
			m.load()
			return m.open()
		}
	}
	m.load()
	return m.open()
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case viewMsg:
		if msg.err != nil {
			m.warn(msg.err)
		}
	case progressMsg:
		m.busy = fmt.Sprintf("Copying and checking: %d of %d", msg.done, msg.total)
	case savedMsg:
		return m, m.finished(msg)
	case undoneMsg:
		return m, m.undone(msg)
	case tea.KeyMsg:
		return m, m.key(msg)
	}
	return m, nil
}

func (m *model) key(k tea.KeyMsg) tea.Cmd {
	s := k.String()
	if m.busy != "" {
		if s == "q" || s == "ctrl+c" {
			m.leaving = true
			m.stop.Store(true)
			m.say("Finishing the current photo, then quitting...")
		}
		return nil
	}
	if s == "ctrl+c" {
		return tea.Quit
	}
	if m.edit {
		return m.typing(k)
	}
	again := m.again == s
	m.again, m.note = "", ""
	if s == "q" {
		if !again && slices.ContainsFunc(m.jobs, func(j *job) bool { return j.touched && !j.done }) {
			m.again = s
			m.say("Some details you typed are not saved. Press q again to quit anyway.")
			return nil
		}
		return tea.Quit
	}
	if s == "u" {
		return m.startUndo()
	}
	j := m.job()
	if j == nil {
		return nil
	}
	switch s {
	case "enter":
		return m.save(again)
	case "e", "tab":
		return m.focusOn(fDesc)
	case "t":
		return m.focusOn(fTags)
	case "d":
		return m.focusOn(fDate)
	case "s", "n", "right":
		return m.move(1)
	case "b", "left":
		return m.move(-1)
	case "r":
		if m.last == nil {
			m.say("Nothing saved yet to repeat.")
			return nil
		}
		date := j.f[fDate]
		j.f = *m.last
		j.f[fDate] = date
		j.touched = true
		m.load()
		m.say("Copied the previous details. Press enter to save.")
	case "p":
		if p, _, ok := nearest(j.units); ok {
			tags := list(j.f[fTags])
			for _, t := range p.Tags() {
				if !slices.Contains(tags, t) {
					tags = append(tags, t)
				}
			}
			j.f[fTags] = strings.Join(tags, ", ")
			j.touched = true
			m.load()
		} else {
			m.say("No known town near these photos.")
		}
	case "a":
		if j.uncertain {
			j.accept = !j.accept
		}
	case "v":
		_, videos := mains(j.units)
		if len(videos) == 0 || m.scr.v == nil {
			m.say("No videos to play here.")
			return nil
		}
		videos = videos[:min(len(videos), maxVideos)]
		seq := m.scr.next()
		return func() tea.Msg { return viewMsg{m.scr.show(seq, videos, false)} }
	case "o":
		return m.oneByOne()
	case "g":
		return m.regroup()
	case "x":
		if !again {
			m.again = s
			m.say("Reject %s and set the files aside? Press x again to confirm.", count(len(j.units), "item"))
			return nil
		}
		return m.reject()
	}
	return nil
}

func (m *model) focusOn(i int) tea.Cmd {
	m.edit = true
	m.focus = i
	m.inputs[i].CursorEnd()
	return nil
}

func (m *model) stopEditing() {
	m.edit = false
	m.load()
}

func (m *model) typing(k tea.KeyMsg) tea.Cmd {
	m.note = ""
	switch k.String() {
	case "esc":
		m.stopEditing()
		return nil
	case "enter", "down":
		if m.focus == nFields-1 {
			m.stopEditing()
			return nil
		}
		return m.focusOn(m.focus + 1)
	case "shift+tab", "up":
		return m.focusOn(max(m.focus-1, 0))
	case "tab":
		if c := m.suggestions(); len(c) > 0 {
			m.accept(c[0])
			return nil
		}
		return m.focusOn((m.focus + 1) % nFields)
	}
	m.inputs[m.focus].key(k)
	m.store()
	return nil
}

func (m *model) store() {
	j := m.job()
	if v := m.inputs[m.focus].Value(); v != j.f[m.focus] {
		j.f[m.focus] = v
		j.touched = true
		m.refresh()
	}
}

func (m *model) source() words {
	switch m.focus {
	case fTags:
		return m.o.Vocabulary.Tags
	case fPeople:
		return m.o.Vocabulary.People
	case fAlbum:
		return m.o.Vocabulary.Albums
	}
	return nil
}

// suggestions completes the word being typed, unless it is already complete.
func (m *model) suggestions() []string {
	if !m.edit {
		return nil
	}
	v := m.inputs[m.focus].Value()
	var others []string
	if m.focus != fAlbum {
		if i := strings.LastIndex(v, ","); i >= 0 {
			others, v = peopleIn(v[:i]), v[i+1:] // tags have no colons
		}
	}
	if _, whole := m.source()[strings.TrimSpace(v)]; whole {
		return nil
	}
	out := m.source().complete(v, others)
	if m.focus == fPeople { // typing an alias suggests the person
		handles := words{}
		for _, a := range m.o.Vocabulary.Aliases.All() {
			handles[a] = 0
		}
		for _, h := range handles.complete(strings.ReplaceAll(v, "_", "-"), nil) {
			for _, p := range m.o.Vocabulary.Aliases.Owners(h) {
				if !slices.Contains(out, p) && !slices.Contains(others, p) {
					out = append(out, p)
				}
			}
		}
		out = out[:min(len(out), 5)]
	}
	return out
}

func (m *model) accept(word string) {
	in := &m.inputs[m.focus]
	if m.focus == fAlbum {
		in.SetValue(word)
	} else {
		v := in.Value()
		head := ""
		if i := strings.LastIndex(v, ","); i >= 0 {
			head = v[:i+1] + " "
		}
		in.SetValue(head + word + ", ")
	}
	m.store()
}

// oneByOne splits an event so each photo gets its own details, starting from
// what was typed for the event.
func (m *model) oneByOne() tea.Cmd {
	j := m.job()
	if len(j.units) == 1 {
		m.say("This is already a single photo.")
		return nil
	}
	var parts []*job
	for _, u := range j.units {
		p := *j
		p.units, p.single, p.uncertain = []*inbox.Unit{u}, true, u.Taken.Confirm
		p.know()
		p.f = j.f.rebase(j.known, p.known)
		parts = append(parts, &p)
	}
	m.jobs = slices.Replace(m.jobs, m.cur, m.cur+1, parts...)
	m.load()
	m.say("One at a time. Press g to go back to the whole event.")
	return m.open()
}

// regroup joins the event's unfinished photos again, keeping the details of
// the one on screen.
func (m *model) regroup() tea.Cmd {
	j := m.job()
	g := *j
	g.units, g.uncertain = nil, false
	var rest []*job
	at := -1
	for _, o := range m.jobs {
		if o.event != j.event || o.done {
			rest = append(rest, o)
			continue
		}
		if at < 0 {
			at = len(rest)
			rest = append(rest, &g)
		}
		g.units = append(g.units, o.units...)
		g.uncertain = g.uncertain || o.uncertain
	}
	if len(g.units) == len(j.units) {
		m.say("There is nothing else left in this event.")
		return nil
	}
	g.single = false
	g.know()
	g.f = j.f.rebase(j.known, g.known)
	m.jobs, m.cur = rest, at
	m.load()
	return m.open()
}

func (m *model) save(again bool) tea.Cmd {
	j := m.job()
	if j.uncertain && !j.accept && strings.TrimSpace(j.f[fDate]) == "" {
		m.warn(errors.New("These dates are only guesses. Press a to accept them, or d to type a date."))
		return nil
	}
	d, relations, err := j.f.details(j.accept, m.o.Vocabulary.Aliases)
	d.Shown = j.known
	if err != nil {
		m.warn(err)
		return nil
	}
	plan, err := library.Plan(m.o.Library, j.units, d)
	if err != nil {
		m.warn(err)
		return nil
	}
	if d.Description == "" && len(d.Tags) == 0 && !j.differ[fDesc] && !j.differ[fTags] && !again {
		m.again = "enter"
		m.say("No description or tags. Press enter again to file with just the date.")
		return nil
	}
	return m.change(j, false, plan, func(im *library.Importer) (int, error) {
		im.People = library.AddRelations(relations)
		return im.Run(plan)
	})
}

func (m *model) reject() tea.Cmd {
	j := m.job()
	return m.change(j, true, nil, func(im *library.Importer) (int, error) { return im.Reject(j.units) })
}

// change closes the photos and then runs an import or reject in the
// background. plan is what an import will do.
func (m *model) change(j *job, rejected bool, plan []library.Entry, do func(*library.Importer) (int, error)) tea.Cmd {
	m.busy = "Copying and checking"
	if rejected {
		m.busy = "Setting aside"
	}
	m.stop.Store(false)
	total := len(j.units)
	return func() tea.Msg {
		out := savedMsg{job: j, total: total, rejected: rejected}
		if out.err = m.scr.clear(); out.err != nil {
			return out
		}
		im := &library.Importer{Inbox: m.o.Inbox, Trash: m.o.Trash, Library: m.o.Library, Stop: m.stop.Load}
		n := 0
		im.Report = func(library.Entry) { n++; m.send(progressMsg{n, total}) }
		out.done, out.err = do(im)
		out.batch = im.Batch
		for _, e := range plan[:min(out.done, len(plan))] {
			if e.Already() {
				out.already++
			}
		}
		return out
	}
}

func (m *model) finished(r savedMsg) tea.Cmd {
	m.busy = ""
	j := r.job
	if r.done > 0 {
		m.undo = append(m.undo, saved{j, slices.Clone(j.units[:r.done]), r.already, r.batch, r.rejected})
		j.units = j.units[r.done:]
		if !r.rejected {
			m.learn(j.f)
			last := j.f
			m.last = &last
		}
	}
	if len(j.units) == 0 {
		j.done, j.touched = true, false
	}
	if m.leaving {
		m.failed = r.err
		return tea.Quit
	}
	if r.err != nil {
		m.load()
		m.warn(fmt.Errorf("%w. %d of %d were done; if this repeats, quit and start the review again", r.err, r.done, r.total))
		return m.open()
	}
	switch filed := r.done - r.already; {
	case r.rejected:
		m.say("Set aside %s. Press u to undo.", count(r.done, "item"))
	case filed == 0:
		m.say("Nothing new filed: %s already in the library, so set aside. Press u to undo.", count(r.done, "item"))
	case r.already > 0:
		m.say("Filed %s. Set aside %d already in the library. Press u to undo.", count(filed, "item"), r.already)
	default:
		m.say("Filed %s. Press u to undo.", count(filed, "item"))
	}
	return m.move(1)
}

// learn adds the words just used to the suggestions.
func (m *model) learn(f fields) {
	for _, x := range []struct {
		kind  string
		typed []string
		to    map[string]int
	}{{"tag", list(f[fTags]), m.o.Vocabulary.Tags}, {"person", owners(m.o.Vocabulary.Aliases, peopleIn(f[fPeople])), m.o.Vocabulary.People}} {
		for _, raw := range x.typed {
			if w, err := filename.CleanWord(x.kind, raw); err == nil {
				x.to[w]++
			}
		}
	}
	if f[fAlbum] != "" {
		if v, err := library.LoadVocabulary(m.o.Library); err == nil {
			for a, n := range v.Albums {
				m.o.Vocabulary.Albums[a] = n
			}
		}
	}
}

func (m *model) startUndo() tea.Cmd {
	if len(m.undo) == 0 {
		m.say("Nothing to undo in this review. For earlier work, quit and run: darkroom undo")
		return nil
	}
	s := m.undo[len(m.undo)-1]
	m.busy = "Undoing"
	return func() tea.Msg {
		_, err := library.Undo(m.o.Library, m.o.Trash, s.batch)
		return undoneMsg{s, err}
	}
}

func (m *model) undone(r undoneMsg) tea.Cmd {
	m.busy = ""
	if m.leaving {
		m.failed = r.err
		return tea.Quit
	}
	var lost *library.LostError
	if r.err != nil && !errors.As(r.err, &lost) && !errors.Is(r.err, library.ErrPeopleEdited) {
		m.warn(r.err)
		return nil
	}
	m.undo = m.undo[:len(m.undo)-1]
	if lost != nil {
		r.s.units = present(r.s.units)
		if len(r.s.units) == 0 {
			m.warn(r.err)
			return nil
		}
	}
	j := r.s.job
	if !slices.Contains(m.jobs, j) { // regrouped since
		m.jobs = slices.Insert(m.jobs, m.cur, j)
		j.units = nil
	}
	j.units = append(slices.Clone(r.s.units), j.units...)
	j.done, j.touched = false, j.f != known(j.known)
	for _, u := range r.s.units {
		for _, it := range u.Items {
			restat(&it.File)
			it.InLibrary = slices.DeleteFunc(it.InLibrary, func(p string) bool { // the copy was undone
				_, err := os.Lstat(p)
				return err != nil
			})
			for i := range it.Dups {
				restat(&it.Dups[i])
			}
		}
	}
	m.cur = slices.Index(m.jobs, j)
	m.load()
	m.say("Undone: %s back in the inbox.", count(len(r.s.units), "item"))
	if r.err != nil {
		m.warn(r.err)
	}
	return m.open()
}

// present drops files that are not in the inbox any more.
func present(units []*inbox.Unit) []*inbox.Unit {
	gone := func(p string) bool { _, err := os.Lstat(p); return err != nil }
	var out []*inbox.Unit
	for _, u := range units {
		if slices.ContainsFunc(u.Items, func(it *inbox.Item) bool { return gone(it.Path) }) {
			continue
		}
		for _, it := range u.Items {
			it.Dups = slices.DeleteFunc(it.Dups, func(f media.File) bool { return gone(f.Path) })
		}
		out = append(out, u)
	}
	return out
}

// restat accepts the rounding some disks apply to modified dates.
func restat(f *media.File) {
	if info, err := os.Lstat(f.Path); err == nil && info.Size() == f.Size && info.ModTime().Sub(f.ModTime).Abs() <= 2*time.Second {
		f.ModTime = info.ModTime()
	}
}

func nearest(units []*inbox.Unit) (p place.Place, at [2]float64, ok bool) {
	for _, u := range units {
		if lat, lon, found := u.Location(); found {
			p, ok = place.Nearest(lat, lon)
			return p, [2]float64{lat, lon}, ok
		}
	}
	return p, at, false
}

func count(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}
