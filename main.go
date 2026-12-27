// Command darkroom organises photos using descriptive filenames.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"darkroom/internal/cli"
	"darkroom/internal/config"
	"darkroom/internal/filename"
	"darkroom/internal/library"
	"darkroom/internal/viewer"
)

func main() {
	if err := newRoot(os.Getenv, viewer.New(os.Getenv("PHOTO_VIEWER"))).Execute(); err != nil {
		fmt.Fprintln(cli.SafeWriter(os.Stderr), "darkroom:", err)
		os.Exit(1)
	}
}

func newRoot(getenv func(string) string, v viewer.Viewer) *cli.Command {
	root := &cli.Command{
		Use:   "darkroom",
		Short: "Organise photos using descriptive filenames",
		Long:  "Organise photos using descriptive filenames.\n\nDirectories are set with PHOTO_INBOX, PHOTO_TRASH and PHOTO_LIBRARY.",
	}
	root.AddCommand(
		&cli.Command{
			Use: "config", Short: "Show and check your directories", Args: cli.NoArgs,
			RunE: func(c *cli.Command, _ []string) error {
				return showConfig(getenv, bufio.NewReader(c.InOrStdin()), c.OutOrStdout())
			},
		},
		&cli.Command{
			Use: "parse <name>...", Short: "Show the details stored in filenames", Args: cli.MinimumNArgs(1),
			RunE: func(c *cli.Command, args []string) error { return parse(args, c.OutOrStdout()) },
		},
		&cli.Command{
			Use: "view <image>...", Short: "Open images in Preview; press Enter to close them", Args: cli.MinimumNArgs(1),
			RunE: func(c *cli.Command, args []string) error {
				if err := v.Open(args...); err != nil {
					return err
				}
				fmt.Fprint(c.OutOrStdout(), "Press Enter to close. ")
				bufio.NewReader(c.InOrStdin()).ReadString('\n')
				return v.Close(args...)
			},
		},
		scanCommand(getenv),
		reviewCommand(getenv, v),
		importCommand(getenv),
		undoCommand(getenv),
		searchCommand(getenv),
		openCommand(getenv, v),
		showCommand(getenv),
		editCommand(getenv),
		wordsCommand(getenv, library.Tags, "tags", "tag"),
		wordsCommand(getenv, library.People, "people", "person"),
		albumsCommand(getenv),
		reindexCommand(getenv),
	)
	return root
}

func showConfig(getenv func(string) string, in *bufio.Reader, out io.Writer) error {
	c, err := config.Load(getenv)
	if err != nil {
		return err
	}
	for _, name := range config.Vars {
		dir := c.Dir(name)
		if dir == "" {
			dir = "(not set)"
		}
		fmt.Fprintf(out, "%-14s %s\n", name, dir)
	}
	if err := c.Require(config.Vars...); err != nil {
		return err
	}
	for _, name := range c.Missing() {
		fmt.Fprintf(out, "%s does not exist. Create it? [y/N] ", c.Dir(name))
		answer, _ := in.ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			fmt.Fprintln(out, "Not created.")
			continue
		}
		if err := os.MkdirAll(c.Dir(name), 0o755); err != nil {
			return err
		}
		fmt.Fprintln(out, "Created.")
	}
	return nil
}

func parse(names []string, out io.Writer) error {
	var errs []error
	for _, s := range names {
		n, err := filename.Parse(s)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s, err))
			continue
		}
		fmt.Fprintf(out, "Date         %s\n", n.Date)
		if n.Seq > 0 {
			fmt.Fprintf(out, "Number       %d\n", n.Seq)
		}
		fmt.Fprintf(out, "Description  %s\nTags         %s\nPeople       %s\nType         %s\n\n",
			n.Description, strings.Join(n.Tags, ", "), strings.Join(n.People, ", "), n.Ext)
	}
	return errors.Join(errs...)
}
