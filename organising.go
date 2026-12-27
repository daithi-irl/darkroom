package main

import (
	"bufio"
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
			filed, rejected, err := review.Run(review.Options{
				Inbox: in, Trash: c.Dir(config.TrashVar), Library: c.Dir(config.LibraryVar),
				Viewer: v, Vocabulary: vocab, Groups: inbox.GroupUnits(r.Units, gap),
			})
			fmt.Fprintf(out, "Filed %d, rejected %d.\n", filed, rejected)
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
				fmt.Fprintf(out, "  %s\n    -> %s\n", r.From, r.To)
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
// change is for every photo in the library.
func relabel(cmd *cli.Command, root string, all bool, only []string, yes bool, change func(*filename.Name)) (bool, error) {
	plan, err := library.PlanRelabel(root, all, only, change)
	if err != nil {
		return false, err
	}
	out := cmd.OutOrStdout()
	if len(plan) == 0 {
		fmt.Fprintln(out, "No photos need to change.")
		return true, nil
	}
	for _, r := range plan[:min(5, len(plan))] {
		fmt.Fprintf(out, "%s\n  -> %s\n", filepath.Base(r.From), filepath.Base(r.To))
	}
	if n := len(plan) - 5; n > 0 {
		fmt.Fprintf(out, "... and %d more\n", n)
	}
	if !yes && !confirm(cmd, fmt.Sprintf("Rename %s?", count(len(plan), "file"))) {
		return false, nil
	}
	n, err := library.ApplyRenames(root, plan)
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
	listAll := &cli.Command{
		Use: "list", Short: "Show every " + one + " and how many photos use it", Args: cli.NoArgs,
		RunE: func(cmd *cli.Command, _ []string) error {
			_, have, _, err := setup(nil)
			if err != nil {
				return err
			}
			printCounts(cmd.OutOrStdout(), have)
			return nil
		},
	}
	add := &cli.Command{
		Use: "add <" + one + ">...", Short: "Add to the suggestions before using it", Args: cli.MinimumNArgs(1),
		RunE: func(cmd *cli.Command, args []string) error {
			lib, _, w, err := setup(args)
			if err != nil {
				return err
			}
			if err := library.EditWords(lib, k, w, nil); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Added:", strings.Join(w, ", "))
			return nil
		},
	}
	replace := func(merge bool) func(*cli.Command, []string) error {
		return func(cmd *cli.Command, args []string) error {
			lib, have, w, err := setup(args)
			if err != nil {
				return err
			}
			if _, ok := have[w[0]]; !ok {
				return fmt.Errorf("no %s called %s", one, w[0])
			}
			if w[0] == w[1] {
				return errors.New("those are the same")
			}
			_, exists := have[w[1]]
			if exists && !merge {
				return fmt.Errorf("%s already exists; to combine them: darkroom %s merge %s %s", w[1], name, w[0], w[1])
			}
			if !exists && merge {
				return fmt.Errorf("no %s called %s; to rename: darkroom %s rename %s %s", one, w[1], name, w[0], w[1])
			}
			ok, err := relabel(cmd, lib, true, nil, yes, swap(w[0], w[1]))
			if !ok || err != nil {
				return err
			}
			return library.EditWords(lib, k, []string{w[1]}, []string{w[0]})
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
			if _, ok := have[w[0]]; !ok {
				return fmt.Errorf("no %s called %s", one, w[0])
			}
			ok, err := relabel(cmd, lib, true, nil, yes, swap(w[0], ""))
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
	return root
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
	var desc string
	var tag, untag, person, unperson []string
	var yes bool
	cmd := &cli.Command{
		Use:   "edit <number or file>...",
		Short: "Change the description, tags or people of photos in the library",
		Long:  "Change the description, tags or people of photos in the library.\nNumbers refer to the latest search results.",
		Args:  cli.MinimumNArgs(1),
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
			for kind, list := range map[string][]string{"tag": untag, "person": unperson} {
				for i := range list {
					if list[i], err = filename.CleanWord(kind, list[i]); err != nil {
						return err
					}
				}
			}
			_, err = relabel(cmd, lib, false, files, yes, func(n *filename.Name) {
				if cmd.Flags().Changed("desc") {
					n.Description = desc
				}
				n.Tags = append(slices.DeleteFunc(n.Tags, func(t string) bool { return slices.Contains(untag, t) }), tag...)
				n.People = append(slices.DeleteFunc(n.People, func(p string) bool { return slices.Contains(unperson, p) }), person...)
			})
			return err
		},
	}
	f := cmd.Flags()
	f.StringVar(&desc, "desc", "", "new description")
	f.StringArrayVar(&tag, "tag", "tag to add (repeat for more)")
	f.StringArrayVar(&untag, "untag", "tag to remove")
	f.StringArrayVar(&person, "person", "person to add")
	f.StringArrayVar(&unperson, "unperson", "person to remove")
	f.BoolVarP(&yes, "yes", "y", false, "do not ask first")
	return cmd
}
