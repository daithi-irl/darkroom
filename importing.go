package main

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"darkroom/internal/cli"
	"darkroom/internal/config"
	"darkroom/internal/filename"
	"darkroom/internal/inbox"
	"darkroom/internal/library"
	"darkroom/internal/media"
)

func scanInbox(c config.Config, only []string) (*inbox.Result, error) {
	return inbox.Scan(inbox.Options{
		Inbox: c.Dir(config.InboxVar), Library: c.Dir(config.LibraryVar), Only: only,
		Now: time.Now(), Zone: time.Local, ReadMeta: media.ReadMeta,
	})
}

func scanCommand(getenv func(string) string) *cli.Command {
	var gap time.Duration
	var files bool
	cmd := &cli.Command{
		Use:   "scan [file or folder]...",
		Short: "Show what is in the inbox: events, dates and duplicates (changes nothing)",
		RunE: func(cmd *cli.Command, args []string) error {
			c, err := config.Load(getenv)
			if err != nil {
				return err
			}
			if err := c.Require(config.InboxVar, config.LibraryVar); err != nil {
				return err
			}
			if gap <= 0 {
				return errors.New("--gap must be more than zero")
			}
			fmt.Fprintln(cmd.ErrOrStderr(), "Reading photos...")
			r, err := scanInbox(c, args)
			if err != nil {
				return err
			}
			printScan(cmd.OutOrStdout(), r, gap, files)
			return nil
		},
	}
	cmd.Flags().DurationVar(&gap, "gap", inbox.DefaultGap, "quiet time that separates two events")
	cmd.Flags().BoolVar(&files, "files", false, "list every file with its date and where the date came from")
	return cmd
}

func printScan(out io.Writer, r *inbox.Result, gap time.Duration, files bool) {
	var photos, videos, dups, filed int
	var size int64
	for _, u := range r.Units {
		if u.Items[0].Kind == media.Video {
			videos++
		} else {
			photos++
		}
		for _, it := range u.Items {
			size += it.Size
			dups += len(it.Dups)
			if len(it.InLibrary) > 0 {
				filed++
			}
		}
	}
	fmt.Fprintf(out, "%s and %s, %s\n", count(photos, "photo"), count(videos, "video"), filename.HumanSize(size))
	if dups > 0 {
		fmt.Fprintf(out, "%s will be set aside\n", count(dups, "exact duplicate"))
	}
	if filed > 0 {
		fmt.Fprintf(out, "%s already in the library\n", count(filed, "file"))
	}
	fmt.Fprintln(out)

	groups := inbox.GroupUnits(r.Units, gap)
	for i, g := range groups {
		fmt.Fprintf(out, "%3d  %-36s %5d", i+1, filename.HumanRange(g.First(), g.Last()), len(g.Units))
		if g.HasLocation {
			fmt.Fprintf(out, "  near %.3f, %.3f", g.Lat, g.Lon)
		}
		if g.Uncertain {
			fmt.Fprint(out, "  DATE UNCERTAIN")
		}
		fmt.Fprintln(out)
		if files {
			for _, u := range g.Units {
				printUnit(out, u)
			}
		}
	}
	if len(r.Others) > 0 {
		fmt.Fprintf(out, "\n%s left alone:%s\n", count(len(r.Others), "other file"), extensions(r.Others))
	}
	for _, p := range r.Problems {
		fmt.Fprintln(out, "Skipped", p)
	}
}

func printUnit(out io.Writer, u *inbox.Unit) {
	names := filepath.Base(u.Items[0].Path)
	for _, it := range u.Items[1:] {
		names += " + " + filepath.Base(it.Path)
	}
	fmt.Fprintf(out, "       %-20s %s  [%s]\n", filename.Human(u.Taken.Date), names, u.Taken.Source)
	for _, it := range u.Items {
		for _, d := range it.Dups {
			fmt.Fprintf(out, "       %-20s   duplicate: %s\n", "", d.Path)
		}
		for _, p := range it.InLibrary {
			fmt.Fprintf(out, "       %-20s   in library: %s\n", "", filepath.Base(p))
		}
	}
}

func importCommand(getenv func(string) string) *cli.Command {
	var d library.Details
	var date, shift string
	var dryRun bool
	cmd := &cli.Command{
		Use:   "import <file or folder>...",
		Short: "Copy inbox photos into the library, check them, then set the originals aside",
		Example: `  darkroom import ~/Pictures/inbox/pompeii --desc "pompeii graffiti" --tag italy --person june --album italy-trip
  darkroom import IMG_1.jpg --date 1998-07 --dry-run`,
		Args: cli.MinimumNArgs(1),
		RunE: func(cmd *cli.Command, args []string) error {
			c, err := config.Load(getenv)
			if err != nil {
				return err
			}
			if err := c.Require(config.Vars...); err != nil {
				return err
			}
			if m := c.Missing(); len(m) > 0 {
				return fmt.Errorf("%s does not exist; run darkroom config to create it", c.Dir(m[0]))
			}
			if date != "" {
				parsed, err := filename.ParseDate(date)
				if err != nil {
					return fmt.Errorf("%w; use 1998, 1998-07, 1998-07-04 or 1998-07-04_143205", err)
				}
				d.Date = &parsed
			}
			if d.Shift, err = library.ParseShift(shift); err != nil {
				return err
			}
			_, aliases, _, err := library.LoadPeople(c.Dir(config.LibraryVar))
			if err != nil {
				return err
			}
			people, relations, err := library.SplitPeople(d.People, aliases)
			if err != nil {
				return err
			}
			d.People = people
			r, err := scanInbox(c, args)
			if err != nil {
				return err
			}
			plan, err := library.Plan(c.Dir(config.LibraryVar), r.Units, d)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			show := func(e library.Entry) { printEntry(out, c.Dir(config.LibraryVar), e) }
			if dryRun {
				for _, e := range plan {
					show(e)
				}
				fmt.Fprintln(out, "Dry run: nothing was changed.")
				return nil
			}
			im := library.Importer{
				Inbox: c.Dir(config.InboxVar), Trash: c.Dir(config.TrashVar), Library: c.Dir(config.LibraryVar), Report: show,
				People: library.AddRelations(relations),
			}
			done, err := im.Run(plan)
			fmt.Fprintf(out, "%d of %d done. Originals are in %s\n", done, len(plan), c.Dir(config.TrashVar))
			return err
		},
	}
	f := cmd.Flags()
	f.StringVar(&d.Description, "desc", "", "description")
	f.StringArrayVar(&d.Tags, "tag", "tag (repeat for more)")
	f.StringArrayVar(&d.People, "person", `person, such as june or "june: sister family" (repeat for more)`)
	f.StringVar(&d.Album, "album", "", `album folder, such as italy-trip or "2025-12 italy-trip"`)
	f.StringVar(&date, "date", "", "date to use instead of the detected one")
	f.StringVar(&shift, "shift", "", "correct a wrong camera clock, such as 1h, -30m or 365d")
	f.BoolVar(&d.AcceptDates, "accept-dates", false, "use uncertain dates without confirming them")
	f.BoolVar(&dryRun, "dry-run", false, "show the new names without copying anything")
	return cmd
}

func printEntry(out io.Writer, root string, e library.Entry) {
	for i, it := range e.Unit.Items {
		to := "already in the library"
		if e.Dst[i] != "" {
			to = e.Dst[i]
			if rel, err := filepath.Rel(root, to); err == nil {
				to = rel
			}
		}
		fmt.Fprintf(out, "%s\n  -> %s\n", filepath.Base(it.Path), to)
		if n := len(it.Dups); n > 0 {
			fmt.Fprintf(out, "     %s set aside\n", count(n, "duplicate"))
		}
	}
}

func count(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

func extensions(paths []string) string {
	n := map[string]int{}
	for _, p := range paths {
		e := strings.ToLower(filepath.Ext(p))
		if e == "" {
			e = "no extension"
		}
		n[e]++
	}
	var out []string
	for e, c := range n {
		out = append(out, fmt.Sprintf(" %s (%d)", e, c))
	}
	slices.Sort(out)
	return strings.Join(out, ",")
}
