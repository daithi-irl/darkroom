package review

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"darkroom/internal/cli"
	"darkroom/internal/filename"
	"darkroom/internal/inbox"
	"darkroom/internal/media"
)

var (
	bold  = lipgloss.NewStyle().Bold(true)
	dim   = lipgloss.NewStyle().Faint(true)
	warnS = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#a33", Dark: "#f88"})
	newS  = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#850", Dark: "#fc6"})
	nameS = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#060", Dark: "#8d8"})
	keyS  = lipgloss.NewStyle().Bold(true)
)

// safe removes control characters, and line breaks too, because everything
// here is shown on one line.
func safe(s string) string { return strings.ReplaceAll(cli.Safe(s), "\n", "?") }

// View draws the screen, listing fewer photos if the window is short.
func (m *model) View() string {
	rows := max(m.h-16, 1)
	for {
		s := m.draw(rows)
		over := strings.Count(s, "\n") + 1 - m.h
		if over <= 0 {
			return s
		}
		if rows == 1 { // as few photos as possible, so drop spacer lines
			lines := strings.Split(s, "\n")
			for i := len(lines) - 2; i > 0 && over > 0; i-- {
				if strings.TrimSpace(lines[i]) == "" {
					lines = append(lines[:i], lines[i+1:]...)
					over--
				}
			}
			return strings.Join(lines, "\n")
		}
		rows = max(rows-over, 1)
	}
}

func (m *model) draw(rows int) string {
	var b strings.Builder
	line := func(s string) { b.WriteString(ansi.Truncate(" "+s, max(m.w-1, 20), "…") + "\n") }
	left := 0
	for _, j := range m.jobs {
		if !j.done {
			left += len(j.units)
		}
	}
	j := m.job()
	if j == nil {
		line(bold.Render("The inbox is finished."))
		line("")
		m.footer(line, "u", "undo", "q", "quit")
		return b.String()
	}

	title := fmt.Sprintf("Event %d of %d", j.event, m.events)
	if j.single {
		at, n := 0, 0
		for _, o := range m.jobs {
			if o.event == j.event && !o.done {
				n++
				if o == j {
					at = n
				}
			}
		}
		if n > 1 {
			title += fmt.Sprintf(", photo %d of %d", at, n)
		}
	}
	line(bold.Render(title) + dim.Render(fmt.Sprintf("   %s left", count(left, "item"))))
	line("")
	if len(j.units) == 1 {
		m.oneUnit(line, j.units[0])
	} else {
		m.event(line, j, rows)
	}
	if j.uncertain {
		if j.accept {
			line(newS.Render("Uncertain dates accepted."))
		} else {
			line(warnS.Render("DATE UNCERTAIN: press a to accept, or d to type one."))
		}
	}
	line("")

	for i, l := range labels {
		mark := "  "
		if m.edit && m.focus == i {
			mark = "> "
		}
		v := safe(j.f[i])
		if m.edit && m.focus == i {
			v = m.inputs[i].view(max(m.w-20, 10))
		} else if v == "" && i == fDate {
			v = dim.Render("as recorded")
		} else if v == "" && j.differ[i] {
			v = dim.Render("each photo keeps its own")
		} else if v == "" {
			v = dim.Render("-")
		} else if j.differ[i] && i != fDesc {
			v += dim.Render("   and each photo's own")
		}
		var fresh []string
		if i == fTags {
			fresh = words(m.o.Vocabulary.Tags).unknown("tag", list(j.f[i]))
		} else if i == fPeople {
			fresh = words(m.o.Vocabulary.People).unknown("person", owners(m.o.Vocabulary.Aliases, peopleIn(j.f[i])))
		}
		if len(fresh) > 0 && !(m.edit && m.focus == i) {
			v += newS.Render("   new: " + strings.Join(fresh, ", "))
		}
		line(mark + bold.Render(fmt.Sprintf("%-12s", l)) + " " + v)
	}
	if c := m.suggestions(); len(c) > 0 {
		line(dim.Render("               tab: ") + bold.Render(safe(c[0])) + dim.Render("   "+safe(strings.Join(c[1:], "   "))))
	} else {
		line("")
	}

	if strings.HasPrefix(m.name, "! ") {
		line("  " + warnS.Render(safe(m.name[2:])))
	} else {
		line("  " + bold.Render(fmt.Sprintf("%-12s", "New name")) + " ")
		for _, part := range strings.Split(ansi.Wrap(safe(m.name), max(m.w-6, 20), "/"), "\n") {
			line("  " + nameS.Render(part))
		}
	}
	line("")
	switch {
	case m.busy != "":
		line(bold.Render(m.busy + "..."))
	case m.note != "" && m.bad:
		for _, part := range strings.Split(ansi.Wrap(safe(m.note), max(m.w-4, 20), ""), "\n") {
			line(warnS.Render(part))
		}
	default:
		line(m.note)
	}
	switch {
	case m.busy != "":
	case m.edit:
		m.footer(line, "enter", "next field", "tab", "complete", "esc", "finish typing")
		if m.focus == fTags {
			line(dim.Render("Separate with commas."))
		} else if m.focus == fPeople {
			line(dim.Render("Separate with commas. Add a relationship after a colon, like june: sister family"))
		} else if m.focus == fDate {
			line(dim.Render("1998, 1998-07, 1998-07-04 or 1998-07-04_143205; or +1h, -30m, +365d to correct the camera clock."))
		}
	default:
		m.footer(line, "enter", "save", "e", "edit", "r", "repeat", "s", "skip", "b", "back", "x", "reject", "u", "undo", "q", "quit")
		more := []string{"t", "tags", "d", "date"}
		if _, _, ok := nearest(j.units); ok {
			more = append(more, "p", "add place")
		}
		if len(j.units) > 1 {
			more = append(more, "o", "one at a time")
		} else if j.single && m.siblings(j) {
			more = append(more, "g", "whole event")
		}
		if _, v := mains(j.units); len(v) > 0 {
			more = append(more, "v", "play videos")
		}
		m.footer(line, more...)
	}
	return b.String()
}

func (m *model) siblings(j *job) bool {
	for _, o := range m.jobs {
		if o != j && o.event == j.event && !o.done {
			return true
		}
	}
	return false
}

// footer lists keys, using as many lines as the window needs.
func (m *model) footer(line func(string), pairs ...string) {
	var s string
	for i := 0; i < len(pairs); i += 2 {
		next := keyS.Render("["+pairs[i]+"]") + " " + dim.Render(pairs[i+1]) + "  "
		if s != "" && ansi.StringWidth(s+next) > m.w-2 {
			line(s)
			s = ""
		}
		s += next
	}
	line(s)
}

func where(units []*inbox.Unit) string {
	p, at, ok := nearest(units)
	if ok {
		return fmt.Sprintf("near %s (%.4f, %.4f)", strings.Join(p.Tags(), ", "), at[0], at[1])
	}
	if at != [2]float64{} {
		return fmt.Sprintf("%.4f, %.4f", at[0], at[1])
	}
	return "not recorded"
}

func (m *model) event(line func(string), j *job, rows int) {
	g := inbox.Group{Units: j.units}
	photos, videos := mains(j.units)
	dups := 0
	for _, u := range j.units {
		for _, it := range u.Items {
			dups += len(it.Dups)
		}
	}
	info := filename.HumanRange(g.First(), g.Last()) + "   " + count(len(photos), "photo")
	if len(videos) > 0 {
		info += ", " + count(len(videos), "video")
	}
	if dups > 0 {
		info += ", " + count(dups, "duplicate")
	}
	line(info)
	line("Location  " + where(j.units))
	line("")
	for i, u := range j.units {
		if i == rows && len(j.units) > rows+1 {
			line(dim.Render(fmt.Sprintf("  ... and %d more", len(j.units)-i)))
			break
		}
		line(dim.Render(fmt.Sprintf("  %-18s", filename.Human(u.Taken.Date))) + " " + names(u) + dim.Render("  "+safe(u.Items[0].Meta.Camera)))
	}
	if len(photos) > maxPhotos && m.scr.v != nil {
		line(dim.Render(fmt.Sprintf("  Showing the first %d; press o to see every one.", maxPhotos)))
	}
}

func names(u *inbox.Unit) string {
	s := safe(filepath.Base(u.Items[0].Path))
	for _, it := range u.Items[1:] {
		s += " + " + strings.TrimPrefix(safe(filepath.Ext(it.Path)), ".")
	}
	return s
}

func (m *model) oneUnit(line func(string), u *inbox.Unit) {
	it := u.Items[0]
	row := func(k, v string) { line(dim.Render(fmt.Sprintf("%-9s", k)) + " " + v) }
	var size int64
	dups := 0
	for _, i := range u.Items {
		size += i.Size
		dups += len(i.Dups)
	}
	row("File", names(u))
	taken := filename.Human(u.Taken.Date)
	if u.Taken.Date.HasTime {
		taken = u.Taken.Date.Wall().Format("Mon 2 Jan 2006 15:04:05")
	}
	row("Taken", taken+dim.Render("  from "+u.Taken.Source))
	row("Location", where([]*inbox.Unit{u}))
	or := func(s string) string {
		if s == "" {
			return "not recorded"
		}
		return safe(s)
	}
	row("Camera", or(it.Meta.Camera))
	kind := "photo"
	if it.Kind == media.Video {
		kind = "video"
	}
	row("Size", fmt.Sprintf("%s  %s  %s", filename.HumanSize(size), safe(it.Meta.Pixels), kind))
	if rel, err := filepath.Rel(m.o.Inbox, filepath.Dir(it.Path)); err == nil && rel != "." {
		row("Folder", safe(rel))
	}
	if dups > 0 {
		row("Copies", count(dups, "duplicate")+" will be set aside too")
	}
}
