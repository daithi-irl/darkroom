package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"darkroom/internal/cli"
	"darkroom/internal/config"
	"darkroom/internal/filename"
	"darkroom/internal/inbox"
	"darkroom/internal/library"
	"darkroom/internal/review"
	"darkroom/internal/viewer"
)

// ready loads the settings and checks that the named directories exist.
func ready(getenv func(string) string, names ...string) (config.Config, error) {
	c, err := config.Load(getenv)
	if err != nil {
		return c, err
	}
	if err := c.Require(names...); err != nil {
		return c, err
	}
	for _, m := range c.Missing() {
		if slices.Contains(names, m) {
			return c, fmt.Errorf("%s does not exist; run darkroom config to create it", c.Dir(m))
		}
	}
	return c, nil
}

func reviewCommand(getenv func(string) string, v viewer.Viewer) *cli.Command {
	var gap time.Duration
	var noView bool
	cmd := &cli.Command{
		Use:   "review [file or folder]...",
		Short: "Go through the inbox: view, describe, tag and file each event or photo",
		RunE: func(cmd *cli.Command, args []string) error {
			c, err := ready(getenv, config.Vars...)
			if err != nil {
				return err
			}
			if gap <= 0 {
				return errors.New("--gap must be more than zero")
			}
			out := cmd.OutOrStdout()
			fmt.Fprintln(out, "Reading photos...")
			r, err := scanInbox(c, args)
			if err != nil {
				return err
			}
			for _, p := range r.Problems {
				fmt.Fprintln(out, "Skipped", p)
			}
			if len(r.Units) == 0 {
				fmt.Fprintln(out, "Nothing to review.")
				return nil
			}
			vocab, err := library.LoadVocabulary(c.Dir(config.LibraryVar))
			if err != nil {
				return err
			}
			in, err := filepath.EvalSymlinks(c.Dir(config.InboxVar))
			if err != nil {
				return err
			}
			if noView {
				v = nil
			}
			filed, already, rejected, err := review.Run(review.Options{
				Inbox: in, Trash: c.Dir(config.TrashVar), Library: c.Dir(config.LibraryVar),
				Viewer: v, Vocabulary: vocab, Groups: inbox.GroupUnits(r.Units, gap),
			})
			fmt.Fprintf(out, "Filed %d, rejected %d.\n", filed, rejected)
			if already > 0 {
				fmt.Fprintf(out, "Not filed because the library already had them with the same details: %d.\n", already)
			}
			return err
		},
	}
	cmd.Flags().DurationVar(&gap, "gap", inbox.DefaultGap, "quiet time that separates two events")
	cmd.Flags().BoolVar(&noView, "no-view", false, "do not open photos and videos")
	return cmd
}

func undoCommand(getenv func(string) string) *cli.Command {
	var show, yes bool
	cmd := &cli.Command{
		Use: "undo", Short: "Reverse the latest import, rejection or renaming", Args: cli.NoArgs,
		RunE: func(cmd *cli.Command, _ []string) error {
			c, err := ready(getenv, config.Vars...)
			if err != nil {
				return err
			}
			lib, out := c.Dir(config.LibraryVar), cmd.OutOrStdout()
			h, err := library.History(lib)
			if err != nil {
				return err
			}
			if len(h) == 0 {
				return library.ErrNothingToUndo
			}
			describe := func(b library.Batch) string {
				return fmt.Sprintf("%s  %s", b.Time.Local().Format("2 Jan 2006 15:04"), b.Summary())
			}
			if show {
				for i := len(h) - 1; i >= max(0, len(h)-20); i-- {
					fmt.Fprintln(out, describe(h[i]))
				}
				return nil
			}
			last := h[len(h)-1]
			fmt.Fprintln(out, describe(last))
			for _, r := range last.Records[:min(5, len(last.Records))] {
				fmt.Fprintf(out, "  %s\n", r)
			}
			if n := len(last.Records) - 5; n > 0 {
				fmt.Fprintf(out, "  ... and %d more\n", n)
			}
			if !yes && !confirm(cmd, "Undo this?") {
				return nil
			}
			if _, err := library.Undo(lib, c.Dir(config.TrashVar), last.ID); err != nil {
				return err
			}
			fmt.Fprintln(out, "Undone.")
			return nil
		},
	}
	cmd.Flags().BoolVar(&show, "list", false, "show recent changes instead")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask first")
	return cmd
}

// confirm asks a yes/no question; anything but yes, or no input, means no.
func confirm(cmd *cli.Command, question string) bool {
	fmt.Fprintf(cmd.OutOrStdout(), "%s [y/N] ", question)
	answer, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(answer))
	if a == "y" || a == "yes" {
		return true
	}
	fmt.Fprintln(cmd.OutOrStdout(), "Nothing was changed.")
	return false
}

// relabel previews a change of names, asks, and carries it out. With all, the
// change is for every photo in the library. people, if set, goes with it, and
// album is as for PlanRelabel.
func relabel(cmd *cli.Command, root string, all bool, only []string, yes bool, change func(*filename.Name), people library.PeopleEdit, album *string) (bool, error) {
	plan, err := library.PlanRelabel(root, all, only, change, album)
	if err != nil {
		return false, err
	}
	out := cmd.OutOrStdout()
	if len(plan) == 0 {
		fmt.Fprintln(out, "No photos need to change.")
		if people != nil {
			return true, library.EditPeople(root, people)
		}
		return true, nil
	}
	for _, r := range plan[:min(5, len(plan))] {
		from, to := filepath.Base(r.From), filepath.Base(r.To)
		if filepath.Dir(r.From) != filepath.Dir(r.To) { // show the folders too
			if a, err := filepath.Rel(root, r.From); err == nil {
				from = a
			}
			if b, err := filepath.Rel(root, r.To); err == nil {
				to = b
			}
		}
		fmt.Fprintf(out, "%s\n  -> %s\n", from, to)
	}
	if n := len(plan) - 5; n > 0 {
		fmt.Fprintf(out, "... and %d more\n", n)
	}
	if !yes && !confirm(cmd, fmt.Sprintf("Rename %s?", count(len(plan), "file"))) {
		return false, nil
	}
	n, err := library.Relabel(root, plan, people)
	fmt.Fprintf(out, "Renamed %s. To reverse this: darkroom undo\n", count(n, "file"))
	return err == nil, err
}

// wordsCommand builds "darkroom tags" and "darkroom people".
func wordsCommand(getenv func(string) string, k library.Kind, name, one string) *cli.Command {
	root := &cli.Command{Use: name, Short: "List and manage " + name}
	var yes bool
	setup := func(raw []string) (string, map[string]int, []string, error) {
		c, err := ready(getenv, config.LibraryVar)
		if err != nil {
			return "", nil, nil, err
		}
		lib := c.Dir(config.LibraryVar)
		v, err := library.LoadVocabulary(lib)
		if err != nil {
			return "", nil, nil, err
		}
		var words []string
		for _, r := range raw {
			w, err := filename.CleanWord(one, r)
			if err != nil {
				return "", nil, nil, err
			}
			words = append(words, w)
		}
		have := v.Tags
		if k == library.People {
			have = v.People
		}
		return lib, have, words, nil
	}
	// swap replaces one word with another ("" to drop it) on every photo.
	swap := func(from, to string) func(*filename.Name) {
		return func(n *filename.Name) {
			list := k.Words(n)
			i := slices.Index(*list, from)
			if i < 0 {
				return
			}
			*list = slices.Delete(*list, i, i+1)
			if to != "" {
				*list = append(*list, to)
			}
		}
	}
	// move makes the same change in the people file: to what is said about a
	// person, or to a tag that people have.
	move := func(from, to string) library.PeopleEdit {
		if k == library.Tags {
			return library.ReplaceTag(from, to)
		}
		return library.MovePerson(from, to)
	}
	// notAlias explains a name that is only an alias, which these commands do
	// not look up: they act on what the photos say.
	notAlias := func(lib, w string) error {
		if k != library.People {
			return nil
		}
		known, err := library.LoadPeople(lib)
		if err != nil {
			return err
		}
		if own := known.Aliases.Person(w); own != w {
			return fmt.Errorf("%s is an alias of %s; use that name, or first: darkroom people alias %s %s --remove", w, own, own, w)
		}
		return nil
	}
	// tagged returns the people who have a tag.
	tagged := func(lib, tag string) ([]string, error) {
		if k != library.Tags {
			return nil, nil
		}
		known, err := library.LoadPeople(lib)
		return known.Tags.Who(tag), err
	}
	sayTagged := func(cmd *cli.Command, lib, tag string) (bool, error) {
		who, err := tagged(lib, tag)
		if len(who) > 0 {
			fmt.Fprintf(cmd.OutOrStdout(), "Also changes these people: %s\n", strings.Join(who, ", "))
		}
		return len(who) > 0, err
	}
	listAll := &cli.Command{
		Use: "list", Short: "Show every " + one + " and how many photos use it", Args: cli.NoArgs,
		RunE: func(cmd *cli.Command, _ []string) error {
			lib, have, _, err := setup(nil)
			if err != nil {
				return err
			}
			if k == library.People {
				return printPeople(cmd.OutOrStdout(), lib, have)
			}
			return printTags(cmd.OutOrStdout(), lib, have)
		},
	}
	var relations []string
	add := &cli.Command{
		Use: "add <" + one + ">...", Short: "Add to the suggestions before using it", Args: cli.MinimumNArgs(1),
		RunE: func(cmd *cli.Command, args []string) error {
			var related library.Relations
			if k == library.People {
				lib, _, _, err := setup(nil)
				if err != nil {
					return err
				}
				known, err := library.LoadPeople(lib)
				if err != nil {
					return err
				}
				if args, related, err = library.SplitPeople(args, known.Aliases); err != nil {
					return err
				}
				all, err := library.CleanRelations(strings.Join(relations, ","))
				if err != nil {
					return err
				}
				if len(relations) > 0 && len(all) == 0 {
					return errors.New("--relation is empty")
				}
				for _, p := range args {
					if len(all) > 0 {
						related[p] = append(related[p], all...)
					}
				}
			}
			lib, _, w, err := setup(args)
			if err != nil {
				return err
			}
			// Someone with a relationship is suggested because of that.
			plain := slices.DeleteFunc(slices.Clone(w), func(s string) bool { return len(related[s]) > 0 })
			if len(plain) > 0 {
				if err := library.EditWords(lib, k, plain, nil); err != nil {
					return err
				}
			}
			out := cmd.OutOrStdout()
			if len(related) == 0 {
				fmt.Fprintln(out, "Added:", strings.Join(w, ", "))
				return nil
			}
			if err := library.EditPeople(lib, library.AddRelations(related)); err != nil {
				return err
			}
			now, err := library.LoadPeople(lib)
			if err != nil {
				return err
			}
			for _, p := range w {
				if rels := now.Relations[p]; len(rels) > 0 {
					fmt.Fprintf(out, "Added: %s (%s)\n", p, strings.Join(rels, ", "))
				} else {
					fmt.Fprintln(out, "Added:", p)
				}
			}
			return nil
		},
	}
	if k == library.People {
		add.Example = "  darkroom people add june --relation sister --relation family"
		add.Flags().StringArrayVar(&relations, "relation", "how they are related to you, such as sister (repeat for more)")
	}
	replace := func(merge bool) func(*cli.Command, []string) error {
		return func(cmd *cli.Command, args []string) error {
			lib, have, w, err := setup(args)
			if err != nil {
				return err
			}
			if err := notAlias(lib, w[0]); err != nil {
				return err
			}
			if _, ok := have[w[0]]; !ok {
				return fmt.Errorf("no %s called %s", one, w[0])
			}
			if w[0] == w[1] {
				return errors.New("those are the same")
			}
			// Someone may take one of their own aliases as their name.
			if err := notAlias(lib, w[1]); err != nil && (merge || !isAlias(lib, w[0], w[1])) {
				return err
			}
			_, exists := have[w[1]]
			if exists && !merge {
				return fmt.Errorf("%s already exists; to combine them: darkroom %s merge %s %s", w[1], name, w[0], w[1])
			}
			if !exists && merge {
				return fmt.Errorf("no %s called %s; to rename: darkroom %s rename %s %s", one, w[1], name, w[0], w[1])
			}
			onPeople, err := sayTagged(cmd, lib, w[0])
			if err != nil {
				return err
			}
			ok, err := relabel(cmd, lib, true, nil, yes, swap(w[0], w[1]), move(w[0], w[1]), nil)
			if !ok || err != nil {
				return err
			}
			return library.ReplaceWord(lib, k, w[0], w[1], have[w[0]] > 0 || onPeople)
		}
	}
	rename := &cli.Command{Use: "rename <old> <new>", Short: "Rename on every photo", Args: cli.ExactArgs(2), RunE: replace(false)}
	merge := &cli.Command{Use: "merge <from> <into>", Short: "Combine two into one", Args: cli.ExactArgs(2), RunE: replace(true)}
	remove := &cli.Command{
		Use: "remove <" + one + ">", Short: "Take it off every photo (the photos stay)", Args: cli.ExactArgs(1),
		RunE: func(cmd *cli.Command, args []string) error {
			lib, have, w, err := setup(args)
			if err != nil {
				return err
			}
			if err := notAlias(lib, w[0]); err != nil {
				return err
			}
			if _, ok := have[w[0]]; !ok {
				return fmt.Errorf("no %s called %s", one, w[0])
			}
			if _, err := sayTagged(cmd, lib, w[0]); err != nil {
				return err
			}
			ok, err := relabel(cmd, lib, true, nil, yes, swap(w[0], ""), move(w[0], ""), nil)
			if !ok || err != nil {
				return err
			}
			return library.EditWords(lib, k, nil, w)
		},
	}
	for _, c := range []*cli.Command{rename, merge, remove} {
		c.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask first")
	}
	root.AddCommand(listAll, add, rename, merge, remove)
	if k == library.People {
		root.AddCommand(relationCommand(setup), aliasCommand(setup), personTagCommand(setup))
	}
	return root
}

// relationCommand builds "darkroom people set".
func relationCommand(setup func([]string) (string, map[string]int, []string, error)) *cli.Command {
	var none bool
	cmd := &cli.Command{
		Use:   "set <person> <relationship>...",
		Short: "Say how someone is related to you, such as sister family",
		Long: "Say how someone is related to you. This replaces what was set before.\nIt is kept in " + library.PeopleFile +
			" in your library, which you can also edit yourself.",
		Example: "  darkroom people set june sister family\n  darkroom search --relation family",
		Args:    cli.MinimumNArgs(1),
		RunE: func(cmd *cli.Command, args []string) error {
			lib, have, w, err := setup(args[:1])
			if err != nil {
				return err
			}
			known, err := library.LoadPeople(lib)
			if err != nil {
				return err
			}
			w[0] = known.Aliases.Person(w[0])
			rels, err := library.CleanRelations(strings.Join(args[1:], ","))
			if err != nil {
				return err
			}
			if none == (len(rels) > 0) {
				return errors.New("give at least one relationship, or --clear to remove them")
			}
			if err := library.EditPeople(lib, library.SetRelations(w[0], rels)); err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if none {
				fmt.Fprintf(out, "%s: no relationships\n", w[0])
				return nil
			}
			fmt.Fprintf(out, "%s: %s\n", w[0], strings.Join(rels, ", "))
			if have[w[0]] == 0 {
				fmt.Fprintf(out, "%s is not on any photo yet. Check the spelling if that is a surprise.\n", w[0])
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&none, "clear", false, "remove their relationships")
	return cmd
}

// isAlias says whether a name is one of a person's own aliases.
func isAlias(lib, person, name string) bool {
	known, err := library.LoadPeople(lib)
	return err == nil && slices.Contains(known.Aliases[person], name)
}

// aliasCommand builds "darkroom people alias".
func aliasCommand(setup func([]string) (string, map[string]int, []string, error)) *cli.Command {
	var remove bool
	cmd := &cli.Command{
		Use:   "alias <person> <alias>...",
		Short: "Add other names for someone, such as an online handle",
		Long: "Add other names for someone, such as an online handle. Searches find them by any\nof their names. Aliases are kept in " +
			library.PeopleFile + " in your library, and photos are not renamed.",
		Example: "  darkroom people alias june junebug jb_92\n  darkroom search --person jb_92",
		Args:    cli.MinimumNArgs(2),
		RunE: func(cmd *cli.Command, args []string) error {
			lib, have, w, err := setup(args[:1])
			if err != nil {
				return err
			}
			names, err := library.CleanAliases(args[1:])
			if err != nil {
				return err
			}
			if len(names) == 0 {
				return errors.New("the alias is empty")
			}
			known, err := library.LoadPeople(lib)
			if err != nil {
				return err
			}
			person := known.Aliases.Person(w[0])
			now := slices.Clone(known.Aliases[person])
			for _, a := range names {
				i := slices.Index(now, a)
				if remove {
					if i < 0 {
						return fmt.Errorf("%s has no alias %s", person, a)
					}
					now = slices.Delete(now, i, i+1)
					continue
				}
				if i >= 0 {
					continue
				}
				if a == person {
					return fmt.Errorf("%s is already their name", a)
				}
				if who := known.Aliases.Owners(a); len(who) > 0 {
					return fmt.Errorf("%s is already an alias of %s", a, strings.Join(who, ", "))
				}
				if _, ok := have[a]; ok {
					return fmt.Errorf("%s is already a person; if they are the same, first: darkroom people merge %s %s", a, a, person)
				}
				now = append(now, a)
			}
			if err := library.EditPeople(lib, library.SetAliases(person, now)); err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if len(now) == 0 {
				fmt.Fprintf(out, "%s: no aliases\n", person)
				return nil
			}
			fmt.Fprintf(out, "%s: also %s\n", person, strings.Join(now, ", "))
			if have[person] == 0 {
				fmt.Fprintf(out, "%s is not on any photo yet. Check the spelling if that is a surprise.\n", person)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&remove, "remove", false, "remove these aliases instead")
	return cmd
}

// personTagCommand builds "darkroom people tag".
func personTagCommand(setup func([]string) (string, map[string]int, []string, error)) *cli.Command {
	var remove bool
	cmd := &cli.Command{
		Use:   "tag <person> <tag>...",
		Short: "Add tags to a person, such as hiker or dublin",
		Long: "Add tags to a person, such as hiker or dublin. Searching for the tag then finds\nevery photo they are on. People and photos share the same tags. Who has which is\nkept in " +
			library.PeopleFile + " in your library.",
		Example: "  darkroom people tag june hiker dublin\n  darkroom search --tag hiker",
		Args:    cli.MinimumNArgs(2),
		RunE: func(cmd *cli.Command, args []string) error {
			lib, have, w, err := setup(args[:1])
			if err != nil {
				return err
			}
			tags, err := library.CleanPersonTags(strings.Split(strings.Join(args[1:], ","), ","))
			if err != nil {
				return err
			}
			if len(tags) == 0 {
				return errors.New("the tag is empty")
			}
			known, err := library.LoadPeople(lib)
			if err != nil {
				return err
			}
			person := known.Aliases.Person(w[0])
			now := slices.Clone(known.Tags[person])
			for _, t := range tags {
				i := slices.Index(now, t)
				switch {
				case remove && i < 0:
					return fmt.Errorf("%s has no tag %s", person, t)
				case remove:
					now = slices.Delete(now, i, i+1)
				case i < 0:
					now = append(now, t)
				}
			}
			if err := library.EditPeople(lib, library.SetPersonTags(person, now)); err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if len(now) == 0 {
				fmt.Fprintf(out, "%s: no tags\n", person)
				return nil
			}
			fmt.Fprintf(out, "%s: tagged %s\n", person, strings.Join(now, ", "))
			if have[person] == 0 {
				fmt.Fprintf(out, "%s is not on any photo yet. Check the spelling if that is a surprise.\n", person)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&remove, "remove", false, "remove these tags instead")
	return cmd
}

// printPeople is printCounts with what is said about each person.
func printPeople(out io.Writer, lib string, have map[string]int) error {
	known, err := library.LoadPeople(lib)
	if err != nil {
		return err
	}
	printProblems(out, known.Problems)
	if len(have) == 0 {
		fmt.Fprintln(out, "None yet.")
		return nil
	}
	width := 0
	for p := range have {
		width = max(width, utf8.RuneCountInString(p))
	}
	for _, p := range slices.Sorted(maps.Keys(have)) {
		line := fmt.Sprintf("%6d  %-*s  %s", have[p], width, p, strings.Join(known.Relations[p], ", "))
		if a := known.Aliases[p]; len(a) > 0 {
			line = strings.TrimRight(line, " ") + "  (also " + strings.Join(a, ", ") + ")"
		}
		if t := known.Tags[p]; len(t) > 0 {
			line = strings.TrimRight(line, " ") + "  -- " + strings.Join(t, ", ")
		}
		fmt.Fprintln(out, strings.TrimRight(line, " "))
	}
	return nil
}

func albumsCommand(getenv func(string) string) *cli.Command {
	return &cli.Command{
		Use: "albums", Short: "List albums and how many photos they hold", Args: cli.NoArgs,
		RunE: func(cmd *cli.Command, _ []string) error {
			c, err := ready(getenv, config.LibraryVar)
			if err != nil {
				return err
			}
			v, err := library.LoadVocabulary(c.Dir(config.LibraryVar))
			if err != nil {
				return err
			}
			printCounts(cmd.OutOrStdout(), v.Albums)
			return nil
		},
	}
}

// printTags is printCounts with the people who have each tag.
func printTags(out io.Writer, lib string, have map[string]int) error {
	known, err := library.LoadPeople(lib)
	if err != nil {
		return err
	}
	if len(have) == 0 {
		fmt.Fprintln(out, "None yet.")
	}
	for _, t := range slices.Sorted(maps.Keys(have)) {
		line := fmt.Sprintf("%6d  %s", have[t], t)
		if who := known.Tags.Who(t); len(who) > 0 {
			line += "  (people: " + strings.Join(who, ", ") + ")"
		}
		fmt.Fprintln(out, line)
	}
	return nil
}

func printCounts(out io.Writer, m map[string]int) {
	if len(m) == 0 {
		fmt.Fprintln(out, "None yet.")
		return
	}
	var words []string
	for w := range m {
		words = append(words, w)
	}
	slices.Sort(words)
	for _, w := range words {
		fmt.Fprintf(out, "%6d  %s\n", m[w], w)
	}
}

func editCommand(getenv func(string) string) *cli.Command {
	var desc, date, album string
	var tag, untag, person, unperson []string
	var yes bool
	cmd := &cli.Command{
		Use:   "edit <number or file>...",
		Short: "Change the details of photos in the library",
		Long:  "Change the description, tags, people, date or album of photos in the library.\nNumbers refer to the latest search results.",
		Example: "  darkroom edit 3 --desc \"temple of apollo\" --tag ruins\n  darkroom edit 2-5 --album italy-trip\n" +
			"  darkroom edit 3 --date 1998-07",
		Args: cli.MinimumNArgs(1),
		RunE: func(cmd *cli.Command, args []string) error {
			c, err := ready(getenv, config.LibraryVar)
			if err != nil {
				return err
			}
			lib := c.Dir(config.LibraryVar)
			files, err := resolveResults(lib, args)
			if err != nil {
				return err
			}
			for _, f := range files {
				if rel, err := filepath.Rel(lib, f); err != nil || !filepath.IsLocal(rel) {
					return fmt.Errorf("%s is not in the library", f)
				}
				if _, err := filename.Parse(f); err != nil {
					return fmt.Errorf("%s: %w", filepath.Base(f), err)
				}
			}
			known, err := library.LoadPeople(lib)
			if err != nil {
				return err
			}
			var newDate *filename.Date
			if cmd.Flags().Changed("date") {
				d, err := filename.ParseDate(date)
				if err != nil {
					return fmt.Errorf("%w; use 1998, 1998-07, 1998-07-04 or 1998-07-04_143205", err)
				}
				newDate = &d
			}
			var toAlbum *string
			if cmd.Flags().Changed("album") {
				toAlbum = &album
			}
			person, relations, err := library.SplitPeople(person, known.Aliases)
			if err != nil {
				return err
			}
			for kind, list := range map[string][]string{"tag": untag, "person": unperson} {
				for i := range list {
					if list[i], err = filename.CleanWord(kind, list[i]); err != nil {
						return err
					}
				}
			}
			for _, p := range slices.Clone(unperson) {
				unperson = append(unperson, known.Aliases.Names(p)...)
			}
			_, err = relabel(cmd, lib, false, files, yes, func(n *filename.Name) {
				if cmd.Flags().Changed("desc") {
					n.Description = desc
				}
				if newDate != nil {
					n.Date = *newDate
				}
				n.Tags = append(slices.DeleteFunc(n.Tags, func(t string) bool { return slices.Contains(untag, t) }), tag...)
				n.People = append(slices.DeleteFunc(n.People, func(p string) bool { return slices.Contains(unperson, p) }), person...)
			}, library.AddRelations(relations), toAlbum)
			return err
		},
	}
	f := cmd.Flags()
	f.StringVar(&desc, "desc", "", "new description")
	f.StringArrayVar(&tag, "tag", "tag to add (repeat for more)")
	f.StringArrayVar(&untag, "untag", "tag to remove")
	f.StringArrayVar(&person, "person", `person to add, such as june or "june: sister family"`)
	f.StringArrayVar(&unperson, "unperson", "person to remove")
	f.StringVar(&date, "date", "", "new date, such as 1998, 1998-07 or 1998-07-04_143205")
	f.StringVar(&album, "album", "", `album to move to, such as italy-trip or "2025-12 italy-trip"; "" for none`)
	f.BoolVarP(&yes, "yes", "y", false, "do not ask first")
	return cmd
}
