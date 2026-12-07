package main

import (
	"bufio"
	"io"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// line is one line of input.
type line struct {
	raw     string // as read; what --exec receives, like peco
	display string // what Rex shows and queries match: before NUL with --null, without ANSI codes
	output  string // what is printed: after NUL with --null
}

// readLines reads newline-separated lines, keeping only the last bufferSize
// when it is positive.
func readLines(r io.Reader, nullSep bool, bufferSize int) ([]line, error) {
	var lines []line
	br := bufio.NewReader(r)
	for {
		s, err := br.ReadString('\n')
		if s != "" {
			s = strings.TrimSuffix(strings.TrimSuffix(s, "\n"), "\r")
			lines = append(lines, newLine(s, nullSep))
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	if bufferSize > 0 && len(lines) > bufferSize {
		lines = lines[len(lines)-bufferSize:]
	}
	return lines, nil
}

func newLine(raw string, nullSep bool) line {
	l := line{raw: raw, display: raw, output: raw}
	if nullSep {
		if before, after, ok := strings.Cut(raw, "\x00"); ok {
			l.display, l.output = before, after
		}
	}
	l.display = cleanDisplay(l.display)
	return l
}

var ansiRE = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])`)

// cleanDisplay removes ANSI sequences, which Rex can't show, and turns other
// control characters into spaces.
func cleanDisplay(s string) string {
	s = ansiRE.ReplaceAllString(s, "")
	s = strings.ToValidUTF8(s, "�")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

// truncate cuts s to at most n bytes without splitting a character.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + "…"
}
