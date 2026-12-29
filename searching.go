package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"darkroom/internal/cli"
	"darkroom/internal/config"
	"darkroom/internal/filename"
	"darkroom/internal/index"
	"darkroom/internal/library"
	"darkroom/internal/media"
	"darkroom/internal/place"
	"darkroom/internal/viewer"
)

// maxOpen is how many files "darkroom open" shows without being asked twice.
const maxOpen = 40

func lastSearch(root string) string { return filepath.Join(root, library.StateDir, "last-search.json") }

// saveResults remembers what "open 3" and "edit all" refer to.
func saveResults(root string, paths []string) error {
	data, err := json.Marshal(paths)
	if err != nil {
		return err
	}
	p := lastSearch(root)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o600)
}

func searchCommand(getenv func(string) string) *cli.Command {
	var q index.Query
	var from, to, kind, near string
	var relations, personTags []string
	cmd := &cli.Command{
		Use:   "search [words]...",
		Short: "Find photos by description, date, tag, person, album or place",
		Example: `  darkroom search graffiti --tag italy --person june --from 2025-01
  darkroom search --near pompei --within 20
  darkroom open 3`,
		RunE: func(cmd *cli.Command, args []string) error {
			c, err := ready(getenv, config.LibraryVar)
			if err != nil {
				return err
			}
			lib := c.Dir(config.LibraryVar)
			// Until this search works there are no results, so that "edit all"
			// after a failed one cannot change what an earlier one found.
			if err := saveResults(lib, []string{}); err != nil {
				return err
			}
			q.Text = strings.Join(args, " ")
			for _, d := range []struct {
				flag, s string
				to      **filename.Date
			}{{"--from", from, &q.From}, {"--to", to, &q.To}} {
				if d.s == "" {
					continue
				}
				parsed, err := filename.ParseDate(d.s)
				if err != nil {
					return fmt.Errorf("%s: use 1998, 1998-07 or 1998-07-04", d.flag)
				}
				*d.to = &parsed
			}
			switch kind {
			case "":
			case "photo":
				q.Kind = media.Photo
			case "video":
				q.Kind = media.Video
			default:
				return errors.New("--type must be photo or video")
			}
			known, err := library.LoadPeople(lib)
			if err != nil {
				return err
			}
			q.Names, q.TagsOf = known.Aliases.Names, known.TagsOf
			if len(relations)+len(personTags) > 0 {
				printProblems(cmd.OutOrStdout(), known.Problems)
			}
			byRelation, err := peopleWith(known.Relations, relationship, relations)
			if err != nil {
				return err
			}
			byTag, err := peopleWith(known.Tags, personTag, personTags)
			if err != nil {
				return err
			}
			q.Related = append(byRelation, byTag...)
			if near != "" {
				p, err := findPlace(near)
				if err != nil {
					return err
				}
				q.Near = &p
			}
			x, err := index.Open(lib, media.ReadMeta)
			if err != nil {
				return err
			}
			hits, total, err := x.Search(q)
			if err != nil {
				return err
			}
			var notes []string
			if total == 0 {
				if notes, err = explainNoMatches(lib, q.People, relations, personTags); err != nil {
					return err
				}
			}
			out := cmd.OutOrStdout()
			paths := []string{}
			for i, h := range hits {
				paths = append(paths, h.Path)
				printHit(out, i+1, h, q.Near != nil)
			}
			switch {
			case total == 0:
				fmt.Fprintln(out, "No matches.")
				for _, n := range notes {
					fmt.Fprintln(out, n)
				}
			case total > len(hits):
				fmt.Fprintf(out, "\nShowing %d of %d; use --limit to see more. Open with: darkroom open <number>\n", len(hits), total)
			default:
				fmt.Fprintf(out, "\n%s. Open with: darkroom open <number>\n", strings.Replace(count(total, "match"), "matchs", "matches", 1))
			}
			if n := len(x.Foreign); n > 0 {
				fmt.Fprintf(out, "%s in the library not searched: the name is not in the photo format.\n", count(n, "file"))
			}
			return saveResults(lib, paths)
		},
	}
	f := cmd.Flags()
	f.StringArrayVar(&q.Tags, "tag", "has this tag, or shows someone who does (repeat for more)")
	f.StringArrayVar(&q.People, "person", "shows this person, by name or alias (repeat for more)")
	f.StringArrayVar(&relations, "relation", "shows someone with this relationship to you, such as family")
	f.StringArrayVar(&personTags, "person-tag", "shows someone who has this tag, ignoring the photo's own tags")
	f.StringVar(&q.Album, "album", "", "in an album whose name contains this")
	f.StringVar(&from, "from", "", "taken on or after, such as 2025 or 2025-01")
	f.StringVar(&to, "to", "", "taken on or before; 2025 includes all of 2025")
	f.StringVar(&kind, "type", "", "photo or video")
	f.StringVar(&near, "near", "", `near a place, such as "pompei", "london, canada" or "40.75,14.49"`)
	f.Float64Var(&q.WithinKm, "within", 10, "distance for --near, in km")
	f.IntVar(&q.Limit, "limit", 50, "most results to show; 0 for all")
	return cmd
}

// fact is a kind of thing said about people, for messages.
type fact struct{ one, none string }

var (
	relationship = fact{"relationship", "no relationships are set yet; see darkroom people set --help"}
	personTag    = fact{"tag", "no people have tags yet; see darkroom people tag --help"}
)

// peopleWith finds the people with each of the relationships or tags wanted.
func peopleWith(r library.Relations, kind fact, want []string) ([][]string, error) {
	var who [][]string
	for _, raw := range want {
		w, err := filename.CleanWord(kind.one, raw)
		if err != nil {
			return nil, err
		}
		people := r.Who(w)
		if len(people) == 0 {
			all := r.All()
			if len(all) == 0 {
				return nil, errors.New(kind.none)
			}
			if c := closest(w, all); len(c) > 0 {
				return nil, fmt.Errorf("nobody has the %s %s. Did you mean: %s?", kind.one, w, strings.Join(c, ", "))
			}
			return nil, fmt.Errorf("nobody has the %s %s (you have: %s)", kind.one, w, strings.Join(all, ", "))
		}
		who = append(who, people)
	}
	return who, nil
}

func printProblems(out io.Writer, problems []string) {
	for _, p := range problems {
		fmt.Fprintln(out, "Ignored", p)
	}
}

func findPlace(s string) (place.Place, error) {
	if a, b, ok := strings.Cut(s, ","); ok {
		lat, err1 := strconv.ParseFloat(strings.TrimSpace(a), 64)
		lon, err2 := strconv.ParseFloat(strings.TrimSpace(b), 64)
		if err1 == nil && err2 == nil {
			if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
				return place.Place{}, fmt.Errorf("%s is not a position; give latitude, longitude", s)
			}
			return place.Place{Lat: lat, Lon: lon}, nil
		}
	}
	p, ok := place.Find(s)
	if !ok {
		return p, fmt.Errorf("no town called %q is known; try a larger one nearby, or latitude,longitude", s)
	}
	return p, nil
}

func printHit(out io.Writer, i int, h index.Hit, near bool) {
	n, err := filename.Parse(h.Path)
	if err != nil {
		return
	}
	desc := n.Description
	if desc == "" {
		desc = "(no description)"
	}
	fmt.Fprintf(out, "%3d  %-18s %s", i, filename.Human(n.Date), desc)
	if media.KindOf(h.Path) == media.Video {
		fmt.Fprint(out, "  [video]")
	}
	if near {
		fmt.Fprintf(out, "  %.1f km", h.Km)
	}
	fmt.Fprintln(out)
	var parts []string
	if len(n.Tags) > 0 {
		parts = append(parts, strings.Join(n.Tags, ", "))
	}
	for _, p := range n.People {
		parts = append(parts, "@"+p)
	}
	if h.Album != "" {
		parts = append(parts, "album "+h.Album)
	}
	if len(parts) > 0 {
		fmt.Fprintf(out, "     %-18s %s\n", "", strings.Join(parts, "  "))
	}
}

// resolveResults turns "3", "2-5" and "all" into files from the latest
// search. Anything else is a path.
func resolveResults(lib string, args []string) ([]string, error) {
	var last []string
	load := func() error {
		if last != nil {
			return nil
		}
		data, err := os.ReadFile(lastSearch(lib))
		if err != nil {
			return errors.New("there is no search to choose from yet; run darkroom search first")
		}
		return json.Unmarshal(data, &last)
	}
	var out []string
	for _, a := range args {
		if _, err := os.Lstat(a); err == nil {
			abs, err := filepath.Abs(a)
			if err != nil {
				return nil, err
			}
			real, err := filepath.EvalSymlinks(abs) // as the settings are
			if err != nil {
				return nil, err
			}
			out = append(out, real)
			continue
		}
		lo, hi := 0, 0
		first, end, ranged := strings.Cut(a, "-")
		n, err1 := strconv.Atoi(first)
		m, err2 := n, error(nil)
		if ranged {
			m, err2 = strconv.Atoi(end)
		}
		switch {
		case a == "all":
		case err1 == nil && err2 == nil:
			lo, hi = n, m
		default:
			return nil, fmt.Errorf("%s: no such file or result number", a)
		}
		if err := load(); err != nil {
			return nil, err
		}
		if len(last) == 0 {
			return nil, errors.New("the latest search found nothing; search again first")
		}
		if a == "all" {
			lo, hi = 1, len(last)
		}
		if lo < 1 || hi > len(last) || lo > hi {
			return nil, fmt.Errorf("%s: the latest search has %s", a, count(len(last), "result"))
		}
		for _, p := range last[lo-1 : hi] {
			if _, err := os.Lstat(p); err != nil {
				return nil, fmt.Errorf("%s has moved since the search; search again", filepath.Base(p))
			}
			out = append(out, p)
		}
	}
	return out, nil
}

func openCommand(getenv func(string) string, v viewer.Viewer) *cli.Command {
	var many bool
	cmd := &cli.Command{
		Use: "open <number or file>...", Short: "Open photos from the latest search, such as 3, 2-5 or all", Args: cli.MinimumNArgs(1),
		RunE: func(cmd *cli.Command, args []string) error {
			c, err := ready(getenv, config.LibraryVar)
			if err != nil {
				return err
			}
			files, err := resolveResults(c.Dir(config.LibraryVar), args)
			if err != nil {
				return err
			}
			if len(files) > maxOpen && !many {
				return fmt.Errorf("that is %d files; add --many to open them all", len(files))
			}
			return v.Open(files...)
		},
	}
	cmd.Flags().BoolVar(&many, "many", false, fmt.Sprintf("allow more than %d files", maxOpen))
	return cmd
}

func showCommand(getenv func(string) string) *cli.Command {
	return &cli.Command{
		Use: "show <number or file>...", Short: "Show every detail of photos, from the name and the file itself", Args: cli.MinimumNArgs(1),
		RunE: func(cmd *cli.Command, args []string) error {
			c, err := ready(getenv, config.LibraryVar)
			if err != nil {
				return err
			}
			files, err := resolveResults(c.Dir(config.LibraryVar), args)
			if err != nil {
				return err
			}
			metas, err := media.ReadMeta(files)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			row := func(k, v string) {
				if v != "" {
					fmt.Fprintf(out, "%-12s %s\n", k, v)
				}
			}
			for _, f := range files {
				m := metas[f]
				if n, err := filename.Parse(f); err == nil {
					row("Date", filename.Human(n.Date))
					row("Description", n.Description)
					row("Tags", strings.Join(n.Tags, ", "))
					row("People", strings.Join(n.People, ", "))
				} else {
					row("Name", filepath.Base(f))
				}
				row("Album", library.AlbumOf(f))
				row("Camera", m.Camera)
				row("Pixels", m.Pixels)
				if m.HasGPS {
					at := fmt.Sprintf("%.5f, %.5f", m.Lat, m.Lon)
					if p, ok := place.Nearest(m.Lat, m.Lon); ok {
						at += "  near " + strings.Join(p.Tags(), ", ")
					}
					row("Location", at)
				}
				if info, err := os.Stat(f); err == nil {
					row("Size", filename.HumanSize(info.Size()))
				}
				row("File", f)
				fmt.Fprintln(out)
			}
			return nil
		},
	}
}

func reindexCommand(getenv func(string) string) *cli.Command {
	return &cli.Command{
		Use: "reindex", Short: "Rebuild the search index from the filenames (rarely needed)", Args: cli.NoArgs,
		RunE: func(cmd *cli.Command, _ []string) error {
			c, err := ready(getenv, config.LibraryVar)
			if err != nil {
				return err
			}
			lib := c.Dir(config.LibraryVar)
			if err := index.Remove(lib); err != nil {
				return err
			}
			x, err := index.Open(lib, media.ReadMeta)
			if err != nil {
				return err
			}
			_, n, err := x.Search(index.Query{Limit: 1})
			if err == nil {
				fmt.Fprintf(cmd.OutOrStdout(), "Indexed %s.\n", count(n, "file"))
			}
			return err
		},
	}
}
