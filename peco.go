package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"

	rex "github.com/kazz187/rex-sdk-go"
)

// maxItems is the most items a Rex picker takes.
const maxItems = 2000

// prompter is the part of rex.Client that rex-peco uses.
type prompter interface {
	Pick(ctx context.Context, o rex.PickOptions) (rex.PickItem, error)
	Input(ctx context.Context, o rex.InputOptions) (string, error)
}

// exitStatus ends rex-peco with a status and no message, like peco's
// "ignorable" errors.
type exitStatus int

func (e exitStatus) Error() string { return "exit status " + strconv.Itoa(int(e)) }

type peco struct {
	ui       prompter
	lines    []line
	filename string // input file, or "-" for stdin
	stdout   io.Writer
	stderr   io.Writer

	query          string
	prompt         string
	negationPrefix string
	onCancelError  bool
	exec           string
	printQuery     bool
	select1        bool
	selectAll      bool
	exit0          bool
}

func (p *peco) run(ctx context.Context) error {
	// peco checks these against the lines its initial query leaves.
	matches := p.filter(p.query)
	switch {
	case p.exit0 && len(matches) == 0:
		return exitStatus(1)
	case p.selectAll:
		return p.print(matches)
	case p.select1 && len(matches) == 1:
		return p.print(matches)
	}

	for {
		chosen, err := p.ask(ctx)
		if errors.Is(err, rex.ErrCancelled) {
			if p.onCancelError {
				return exitStatus(1)
			}
			return nil
		}
		if err != nil {
			return describe(err)
		}
		if p.exec == "" {
			return p.print(chosen)
		}
		if err := p.runExec(ctx, chosen); err != nil {
			return fmt.Errorf("failed to execute command: %w", err)
		}
	}
}

// ask shows the picker until the person chooses, and returns the chosen
// line (none when a typed query matches nothing).
//
// Input longer than maxItems is filtered here by the query, and the first
// maxItems matches are shown. Typing a new query and choosing the row that
// uses the typed text filters the whole input again.
func (p *peco) ask(ctx context.Context) ([]int, error) {
	large := len(p.lines) > maxItems
	for {
		cands := p.all()
		title := p.prompt
		if large {
			cands = p.filter(p.query)
			if len(cands) > maxItems {
				title = fmt.Sprintf("%s  (%d of %d matching lines. To search all %d, type a query and choose Use)", p.prompt, maxItems, len(cands), len(p.lines))
			}
		}

		var text string
		if len(cands) == 0 {
			if large {
				title = p.prompt + "  (no lines match)"
			}
			var err error
			if text, err = p.ui.Input(ctx, rex.InputOptions{Title: title, Value: p.query, Timeout: time.Hour}); err != nil {
				return nil, err
			}
		} else {
			shown := cands[:min(len(cands), maxItems)]
			items := make([]rex.PickItem, len(shown))
			for i, n := range shown {
				title := truncate(p.lines[n].display, 512)
				if title == "" {
					title = " " // an empty title shows the ID
				}
				items[i] = rex.PickItem{ID: strconv.Itoa(n), Title: title}
			}
			it, err := p.ui.Pick(ctx, rex.PickOptions{
				Title:      title,
				Value:      p.query,
				Items:      items,
				AllowOther: large || p.printQuery,
				Timeout:    time.Hour,
			})
			if err != nil {
				return nil, err
			}
			if it.ID != "" {
				n, err := strconv.Atoi(it.ID)
				if err != nil || n < 0 || n >= len(p.lines) {
					return nil, fmt.Errorf("unexpected item %q", it.ID)
				}
				return []int{n}, nil
			}
			text = it.Title
		}

		if large && text != p.query {
			p.query = text
			continue
		}
		// Like pressing Enter in peco with this query: the first match.
		p.query = text
		if m := p.filter(text); len(m) > 0 {
			return m[:1], nil
		}
		return nil, nil
	}
}

func (p *peco) all() []int {
	idx := make([]int, len(p.lines))
	for i := range idx {
		idx[i] = i
	}
	return idx
}

func (p *peco) filter(query string) []int {
	m := newMatcher(query, p.negationPrefix)
	var idx []int
	for i, l := range p.lines {
		if m.match(l.display) {
			idx = append(idx, i)
		}
	}
	return idx
}

func (p *peco) print(chosen []int) error {
	var buf bytes.Buffer
	if p.printQuery {
		buf.WriteString(p.query + "\n")
	}
	for _, n := range chosen {
		buf.WriteString(p.lines[n].output + "\n")
	}
	_, err := p.stdout.Write(buf.Bytes())
	return err
}

// runExec runs --exec like peco: through the shell, with the chosen lines
// on stdin and PECO_* variables set.
func (p *peco) runExec(ctx context.Context, chosen []int) error {
	var stdin bytes.Buffer
	for _, n := range chosen {
		stdin.WriteString(p.lines[n].raw + "\n")
	}
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/c", p.exec)
	} else {
		cmd = exec.CommandContext(ctx, "/bin/sh", "-c", p.exec)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = &stdin, p.stdout, p.stderr
	cmd.Env = append(os.Environ(),
		"PECO_FILENAME="+p.filename,
		"PECO_LINE_COUNT="+strconv.Itoa(len(p.lines)),
		"PECO_QUERY="+p.query,
		"PECO_MATCHED_LINE_COUNT="+strconv.Itoa(len(chosen)),
	)
	return cmd.Run()
}

// describe explains prompts that got no answer.
func describe(err error) error {
	var pe *rex.PromptError
	if !errors.As(err, &pe) {
		return err
	}
	switch pe.Reason {
	case "no_client":
		return errors.New("no Rex app is connected to show the picker")
	case "unsupported":
		return errors.New("no connected Rex app can show the picker")
	case "busy":
		return errors.New("every Rex app is already showing a prompt")
	case "timeout":
		return errors.New("nobody chose within an hour")
	}
	return err
}
