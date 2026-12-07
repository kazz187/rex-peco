// rex-peco is peco with Rex's native picker in place of the terminal UI.
// It takes peco's options, reads lines from FILE or stdin, and prints the
// chosen line, so it drops into anything that pipes through peco.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	rex "github.com/kazz187/rex-sdk-go"
	"golang.org/x/term"
)

const version = "0.1.0"

func main() {
	os.Exit(cli(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, nil))
}

type options struct {
	help, version   bool
	query, prompt   string
	rcfile          string
	bufferSize      int
	null            bool
	initialIndex    int
	initialFilter   string
	filters         []string
	negationPrefix  string
	layout          string
	select1, exit0  bool
	selectAll       bool
	onCancel        string
	selectionPrefix string
	exec            string
	printQuery      bool
	color, height   string
	follow          bool
}

// The options, in peco's order, with peco's descriptions. Those that only
// change peco's terminal UI are accepted and have no effect.
var help = []struct{ flag, desc string }{
	{"-h, --help", "show this help message and exit"},
	{"--query", "initial value for query"},
	{"--rcfile", "path to the settings file (ignored)"},
	{"--version", "print the version and exit"},
	{"-b, --buffer-size", "number of lines to keep in search buffer"},
	{"--null", "expect NUL (\\0) as separator for target/output"},
	{"--initial-index", "position of the initial index of the selection (0 base) (ignored)"},
	{"--initial-filter", "specify the default filter (ignored: Rex filters the list)"},
	{"--filter", "restrict the filters available for rotation (ignored)"},
	{"--negation-prefix", "query term prefix that excludes matching lines. Default is '-'.\nPass an empty string to match every term as typed"},
	{"--prompt", "specify the prompt string"},
	{"--layout", "layout to be used. 'top-down', 'bottom-up', or 'top-down-query-bottom' (ignored)"},
	{"--select-1", "select first item and immediately exit if the input contains only 1 item"},
	{"--exit-0", "exit immediately with status 1 if the input is empty"},
	{"--select-all", "select all items and immediately exit"},
	{"--on-cancel", "specify action on user cancel. 'success' or 'error'.\ndefault is 'success'"},
	{"--selection-prefix", "use a prefix to indicate currently selected lines (ignored)"},
	{"--exec", "execute command instead of finishing/terminating peco.\nPlease note that this command will receive selected line(s) from stdin,\nand will be executed via '/bin/sh -c' or 'cmd /c'"},
	{"--print-query", "print out the current query as first line of output"},
	{"--color", "color mode: 'auto' or 'none' (ignored: ANSI codes are removed for display)"},
	{"--height", "display height in lines or percentage (ignored)"},
	{"-f, --follow", "follow streaming input (unsupported: input is read to the end first)"},
}

func usage() string {
	var b strings.Builder
	b.WriteString("\nUsage: rex-peco [options] [FILE]\n\nOptions:\n")
	for _, o := range help {
		desc := strings.ReplaceAll(o.desc, "\n", "\n"+strings.Repeat(" ", 24))
		fmt.Fprintf(&b, "  %-21s %s\n", o.flag, desc)
	}
	return b.String()
}

func newFlagSet(o *options) *flag.FlagSet {
	fs := flag.NewFlagSet("rex-peco", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	str := func(p *string, def string, names ...string) {
		for _, n := range names {
			fs.StringVar(p, n, def, "")
		}
	}
	boolean := func(p *bool, names ...string) {
		for _, n := range names {
			fs.BoolVar(p, n, false, "")
		}
	}
	boolean(&o.help, "h", "help")
	boolean(&o.version, "version")
	str(&o.query, "", "query")
	str(&o.rcfile, "", "rcfile")
	fs.IntVar(&o.bufferSize, "b", 0, "")
	fs.IntVar(&o.bufferSize, "buffer-size", 0, "")
	boolean(&o.null, "null")
	fs.IntVar(&o.initialIndex, "initial-index", 0, "")
	str(&o.initialFilter, "", "initial-filter")
	fs.Func("filter", "", func(s string) error { o.filters = append(o.filters, s); return nil })
	str(&o.negationPrefix, "-", "negation-prefix")
	str(&o.prompt, "", "prompt")
	str(&o.layout, "", "layout")
	boolean(&o.select1, "select-1")
	boolean(&o.exit0, "exit-0")
	boolean(&o.selectAll, "select-all")
	str(&o.onCancel, "", "on-cancel")
	str(&o.selectionPrefix, "", "selection-prefix")
	str(&o.exec, "", "exec")
	boolean(&o.printQuery, "print-query")
	str(&o.color, "auto", "color")
	str(&o.height, "", "height")
	boolean(&o.follow, "f", "follow")
	return fs
}

// parseArgs parses options before and after FILE, as peco does.
func parseArgs(args []string) (options, []string, error) {
	var o options
	fs := newFlagSet(&o)
	var files []string
	for {
		if err := fs.Parse(args); err != nil {
			return o, nil, err
		}
		if fs.NArg() == 0 {
			break
		}
		files = append(files, fs.Arg(0))
		args = fs.Args()[1:]
	}
	switch o.layout {
	case "", "top-down", "bottom-up", "top-down-query-bottom":
	default:
		return o, nil, fmt.Errorf("unknown layout: '%s'", o.layout)
	}
	switch o.onCancel {
	case "", "success", "error":
	default:
		return o, nil, fmt.Errorf("invalid OnCancel value %q: must be \"success\" or \"error\"", o.onCancel)
	}
	return o, files, nil
}

// cli runs rex-peco and returns its exit status. ui is nil except in tests.
func cli(args []string, stdin *os.File, stdout, stderr io.Writer, ui prompter) int {
	fail := func(err error) int {
		fmt.Fprintf(stderr, "Error: %s\n", err)
		return 1
	}
	o, files, err := parseArgs(args)
	if err != nil {
		io.WriteString(stderr, usage())
		return fail(fmt.Errorf("invalid command line options: %w", err))
	}
	if o.help {
		io.WriteString(stdout, usage())
		return 0
	}
	if o.version {
		fmt.Fprintf(stdout, "rex-peco version %s (built with %s)\n", version, runtime.Version())
		return 0
	}

	var in io.Reader
	filename := "-"
	switch {
	case len(files) > 0:
		f, err := os.Open(files[0])
		if err != nil {
			return fail(fmt.Errorf("failed to setup input source: failed to open file for input: %w", err))
		}
		defer f.Close()
		in, filename = f, files[0]
	case !isTerminal(stdin):
		in = stdin
	default:
		return fail(errors.New("failed to setup input source: you must supply something to work with via filename or stdin"))
	}
	lines, err := readLines(in, o.null, o.bufferSize)
	if err != nil {
		return fail(fmt.Errorf("failed to read input: %w", err))
	}

	if ui == nil {
		c, err := rex.NewClient()
		if err != nil {
			return fail(err)
		}
		ui = c
	}
	prompt := o.prompt
	if prompt == "" {
		prompt = "QUERY>"
	}
	p := &peco{
		ui: ui, lines: lines, filename: filename, stdout: stdout, stderr: stderr,
		query: o.query, prompt: prompt, negationPrefix: o.negationPrefix,
		onCancelError: o.onCancel == "error", exec: o.exec, printQuery: o.printQuery,
		select1: o.select1, selectAll: o.selectAll, exit0: o.exit0,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err = p.run(ctx)
	if ctx.Err() != nil {
		return fail(errors.New("received signal"))
	}
	if st, ok := errors.AsType[exitStatus](err); ok {
		return int(st)
	}
	if err != nil {
		return fail(err)
	}
	return 0
}

func isTerminal(f *os.File) bool {
	return f != nil && term.IsTerminal(int(f.Fd()))
}
