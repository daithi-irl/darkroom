// Package cli runs commands with options, using only the standard library.
// Options may come before, after or between the other arguments.
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Command is one command, or a group of them.
type Command struct {
	Use     string // the name, then what it takes: "open <number or file>..."
	Short   string
	Long    string // replaces Short in the command's own help
	Example string
	Args    func([]string) error // nil accepts anything
	RunE    func(*Command, []string) error

	parent *Command
	subs   []*Command
	flags  *Flags
	args   []string
	in     io.Reader
	out    io.Writer
	errOut io.Writer
}

// NoArgs, MinimumNArgs and ExactArgs check how many arguments were given.
func NoArgs(args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("unexpected argument %q", args[0])
	}
	return nil
}

func MinimumNArgs(n int) func([]string) error {
	return func(args []string) error {
		if len(args) < n {
			return fmt.Errorf("needs at least %d argument(s), got %d", n, len(args))
		}
		return nil
	}
}

func ExactArgs(n int) func([]string) error {
	return func(args []string) error {
		if len(args) != n {
			return fmt.Errorf("needs %d argument(s), got %d", n, len(args))
		}
		return nil
	}
}

// AddCommand adds commands to a group.
func (c *Command) AddCommand(subs ...*Command) {
	for _, s := range subs {
		s.parent = c
	}
	c.subs = append(c.subs, subs...)
}

func (c *Command) name() string { n, _, _ := strings.Cut(c.Use, " "); return n }

func (c *Command) path() string {
	if c.parent == nil {
		return c.name()
	}
	return c.parent.path() + " " + c.name()
}

func (c *Command) root() *Command {
	for c.parent != nil {
		c = c.parent
	}
	return c
}

// SetArgs, SetIn and SetOut replace the program's own, for tests.
func (c *Command) SetArgs(a []string) { c.args = a }
func (c *Command) SetIn(r io.Reader)  { c.in = r }
func (c *Command) SetOut(w io.Writer) { c.out, c.errOut = w, w }

func (c *Command) InOrStdin() io.Reader {
	if r := c.root().in; r != nil {
		return r
	}
	return os.Stdin
}

// OutOrStdout and ErrOrStderr return writers that are safe for filenames and
// photo details, which may come from anywhere.
func (c *Command) OutOrStdout() io.Writer {
	if w := c.root().out; w != nil {
		return SafeWriter(w)
	}
	return SafeWriter(os.Stdout)
}

func (c *Command) ErrOrStderr() io.Writer {
	if w := c.root().errOut; w != nil {
		return SafeWriter(w)
	}
	return SafeWriter(os.Stderr)
}

// Safe replaces control characters, which could garble or control the
// terminal. Line breaks are kept.
func Safe(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' {
			return '?'
		}
		return r
	}, s)
}

// SafeWriter applies Safe to everything written to w.
func SafeWriter(w io.Writer) io.Writer { return safeWriter{w} }

type safeWriter struct{ w io.Writer }

func (s safeWriter) Write(p []byte) (int, error) {
	if _, err := io.WriteString(s.w, Safe(string(p))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Execute runs the command that the arguments name.
func (c *Command) Execute() error {
	args := c.args
	if args == nil {
		args = os.Args[1:]
	}
	help := len(args) > 0 && args[0] == "help"
	if help {
		args = args[1:]
	}
	for len(c.subs) > 0 && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		i := slices.IndexFunc(c.subs, func(s *Command) bool { return s.name() == args[0] })
		if i < 0 {
			return fmt.Errorf("unknown command %q; run %s --help to see them all", args[0], c.path())
		}
		c, args = c.subs[i], args[1:]
	}
	if help {
		c.help()
		return nil
	}
	rest, err := c.Flags().parse(args)
	if errors.Is(err, flag.ErrHelp) || (err == nil && c.RunE == nil) {
		c.help()
		return nil
	}
	if err == nil && c.Args != nil {
		err = c.Args(rest)
	}
	if err != nil {
		return fmt.Errorf("%w; run %s --help", err, c.path())
	}
	return c.RunE(c, rest)
}

func (c *Command) help() {
	out := c.OutOrStdout()
	about := c.Long
	if about == "" {
		about = c.Short
	}
	fmt.Fprintf(out, "%s\n\nUsage:\n  %s", about, c.path())
	if len(c.subs) > 0 {
		fmt.Fprint(out, " <command>\n\nCommands:\n")
		width := 0
		for _, s := range c.subs {
			width = max(width, len(s.name()))
		}
		for _, s := range c.subs {
			fmt.Fprintf(out, "  %-*s  %s\n", width, s.name(), s.Short)
		}
		fmt.Fprintf(out, "\nRun %s <command> --help for its options.\n", c.path())
		return
	}
	if _, takes, ok := strings.Cut(c.Use, " "); ok {
		fmt.Fprint(out, " "+takes)
	}
	fmt.Fprintln(out, " [options]")
	if c.Example != "" {
		fmt.Fprintf(out, "\nExamples:\n%s\n", c.Example)
	}
	fmt.Fprint(out, "\nOptions:\n")
	var left, right []string
	c.Flags().set.VisitAll(func(f *flag.Flag) {
		l := "    --" + f.Name
		if s := c.flags.short(f.Name); s != "" {
			l = "-" + s + ", --" + f.Name
		}
		if !isBool(f) {
			l += " " + f.Value.(interface{ kind() string }).kind()
		}
		r := f.Usage
		if d := f.DefValue; d != "" && d != "false" && d != "0" {
			r += " (normally " + d + ")"
		}
		left, right = append(left, l), append(right, r)
	})
	left, right = append(left, "-h, --help"), append(right, "show this help")
	width := 0
	for _, l := range left {
		width = max(width, len(l))
	}
	for i := range left {
		fmt.Fprintf(out, "  %-*s  %s\n", width, left[i], right[i])
	}
}

// Flags holds a command's options.
type Flags struct {
	set    *flag.FlagSet
	shorts map[string]string // letter -> name
}

// Flags returns the command's options.
func (c *Command) Flags() *Flags {
	if c.flags == nil {
		c.flags = &Flags{flag.NewFlagSet(c.name(), flag.ContinueOnError), map[string]string{}}
	}
	return c.flags
}

func (f *Flags) short(name string) string {
	for s, n := range f.shorts {
		if n == name {
			return s
		}
	}
	return ""
}

// value adds the kind of value, for the help text, to a standard option.
type value struct {
	flag.Value
	what string
}

func (v value) kind() string { return v.what }

func (f *Flags) add(name, what, usage string, define func(*flag.FlagSet)) {
	one := flag.NewFlagSet("", flag.ContinueOnError)
	define(one)
	f.set.Var(value{one.Lookup(name).Value, what}, name, usage)
}

func (f *Flags) StringVar(p *string, name, def, usage string) {
	f.add(name, "text", usage, func(s *flag.FlagSet) { s.StringVar(p, name, def, usage) })
}

func (f *Flags) IntVar(p *int, name string, def int, usage string) {
	f.add(name, "number", usage, func(s *flag.FlagSet) { s.IntVar(p, name, def, usage) })
}

func (f *Flags) Float64Var(p *float64, name string, def float64, usage string) {
	f.add(name, "number", usage, func(s *flag.FlagSet) { s.Float64Var(p, name, def, usage) })
}

func (f *Flags) DurationVar(p *time.Duration, name string, def time.Duration, usage string) {
	f.add(name, "time", usage, func(s *flag.FlagSet) { s.DurationVar(p, name, def, usage) })
}

func (f *Flags) BoolVar(p *bool, name string, def bool, usage string) {
	f.set.BoolVar(p, name, def, usage)
}

// BoolVarP also gives the option a one-letter form.
func (f *Flags) BoolVarP(p *bool, name, short string, def bool, usage string) {
	f.BoolVar(p, name, def, usage)
	f.shorts[short] = name
}

// StringArrayVar collects every use of the option.
func (f *Flags) StringArrayVar(p *[]string, name, usage string) {
	f.set.Var(value{(*array)(p), "text"}, name, usage)
}

type array []string

func (a *array) String() string     { return "" }
func (a *array) Set(s string) error { *a = append(*a, s); return nil }

// Changed reports whether the user gave the option.
func (f *Flags) Changed(name string) bool {
	found := false
	f.set.Visit(func(g *flag.Flag) { found = found || g.Name == name })
	return found
}

func isBool(f *flag.Flag) bool {
	b, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
}

// parse sets the options and returns the other arguments. The standard parser
// stops at the first of those, which would ignore options typed after a file.
func (f *Flags) parse(args []string) (rest []string, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" { // everything after this is a file
			return append(rest, args[i+1:]...), nil
		}
		if a == "-" || !strings.HasPrefix(a, "-") {
			rest = append(rest, a)
			continue
		}
		var name, val string
		var given bool
		if long, ok := strings.CutPrefix(a, "--"); ok {
			name, val, given = strings.Cut(long, "=")
		} else {
			name = f.shorts[a[1:]]
		}
		if a == "-h" || a == "--help" {
			return nil, flag.ErrHelp
		}
		opt := f.set.Lookup(name)
		if opt == nil {
			return nil, fmt.Errorf("unknown option %s", a)
		}
		if !given {
			switch {
			case isBool(opt):
				val = "true"
			case i+1 == len(args):
				return nil, fmt.Errorf("%s needs a value", a)
			default:
				i++
				val = args[i]
			}
		}
		if err := f.set.Set(name, val); err != nil {
			return nil, fmt.Errorf("--%s does not accept %q", name, val)
		}
	}
	return rest, nil
}
