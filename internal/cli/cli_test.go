package cli

import (
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

func TestExecute(t *testing.T) {
	for _, tc := range []struct{ args, want string }{
		{"open a b", "[a b] desc= tags=[] yes=false gap=6h0m0s"},
		{"open a --desc x b --tag 1 -y --tag=2", "[a b] desc=x tags=[1 2] yes=true gap=6h0m0s changed"},
		{"open a --desc=", "[a] desc= tags=[] yes=false gap=6h0m0s changed"},
		{"open a --desc -30m --yes=false --gap 2h", "[a] desc=-30m tags=[] yes=false gap=2h0m0s changed"},
		{"open --desc -- a --", "[a] desc=-- tags=[] yes=false gap=6h0m0s changed"},
		{"open -- --desc -y", "[--desc -y] desc= tags=[] yes=false gap=6h0m0s"},
		{"open", "needs at least 1 argument(s), got 0; run tool open --help"},
		{"open a --nope", "unknown option --nope; run tool open --help"},
		{"open a -tag", "unknown option -tag; run tool open --help"},
		{"open a --tag", "--tag needs a value; run tool open --help"},
		{"open a --gap soon", `--gap does not accept "soon"; run tool open --help`},
		{"group sub x", `unexpected argument "x"; run tool group sub --help`},
		{"group sub", "sub ran"},
		{"group nope", `unknown command "nope"; run tool group --help to see them all`},
		{"nope", `unknown command "nope"; run tool --help to see them all`},
	} {
		var out strings.Builder
		if err := testTool(&out, strings.Fields(tc.args)).Execute(); err != nil {
			out.WriteString(err.Error())
		}
		if got := strings.TrimSpace(out.String()); got != tc.want {
			t.Errorf("%s\n got %s\nwant %s", tc.args, got, tc.want)
		}
	}
	for _, args := range []string{"open --help", "open a -h", "help open"} {
		var out strings.Builder
		if err := testTool(&out, strings.Fields(args)).Execute(); err != nil || !strings.Contains(out.String(), "tool open <file>... [options]") ||
			!strings.Contains(out.String(), "-y, --yes") || !strings.Contains(out.String(), "(normally 6h0m0s)") {
			t.Errorf("%s: %v\n%s", args, err, out.String())
		}
	}
	for _, args := range []string{"", "help", "--help"} {
		var out strings.Builder
		if err := testTool(&out, strings.Fields(args)).Execute(); err != nil || !strings.Contains(out.String(), "group") {
			t.Errorf("%q: %v\n%s", args, err, out.String())
		}
	}
}

func testTool(out *strings.Builder, args []string) *Command {
	root := &Command{Use: "tool", Short: "A tool"}
	var desc string
	var tags []string
	var yes bool
	var gap time.Duration
	open := &Command{Use: "open <file>...", Short: "Open", Args: MinimumNArgs(1), RunE: func(c *Command, args []string) error {
		fmt.Fprintf(c.OutOrStdout(), "%v desc=%s tags=%v yes=%v gap=%v", args, desc, tags, yes, gap)
		if c.Flags().Changed("desc") {
			fmt.Fprint(c.OutOrStdout(), " changed")
		}
		return nil
	}}
	open.Flags().StringVar(&desc, "desc", "", "description")
	open.Flags().StringArrayVar(&tags, "tag", "tag")
	open.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask")
	open.Flags().DurationVar(&gap, "gap", 6*time.Hour, "quiet time")
	group := &Command{Use: "group", Short: "A group"}
	group.AddCommand(&Command{Use: "sub", Short: "Sub", Args: NoArgs, RunE: func(c *Command, _ []string) error {
		fmt.Fprint(c.OutOrStdout(), "sub ran")
		return nil
	}})
	root.AddCommand(open, group)
	root.SetArgs(append([]string{}, args...))
	root.SetOut(out)
	return root
}

func TestOutputCannotControlTheTerminal(t *testing.T) {
	var out strings.Builder
	c := &Command{Use: "tool"}
	c.SetOut(&out)
	name := "a\x1b]0;title\a\r\u009b2J\x9bé.jpg\n"
	for _, w := range []io.Writer{c.OutOrStdout(), c.ErrOrStderr()} {
		out.Reset()
		if n, err := fmt.Fprint(w, name); err != nil || n != len(name) {
			t.Errorf("wrote %d, %v", n, err)
		}
		if got := out.String(); got != "a?]0;title???2J\ufffdé.jpg\n" {
			t.Errorf("got %q", got)
		}
	}
}
