package main

import "strings"

// matcher implements peco's default IgnoreCase filter: every term must
// appear, ignoring case, and a term starting with the negation prefix must
// not. rex-peco uses it where Rex's own filter can't help: for the early
// exits and for input too long for one picker.
type matcher struct {
	positive, negative []string
}

func newMatcher(query, negationPrefix string) matcher {
	var m matcher
	for _, tok := range strings.Split(strings.TrimSpace(query), " ") {
		switch {
		case tok == "":
		case negationPrefix == "":
			m.positive = append(m.positive, tok)
		case strings.HasPrefix(tok, `\`+negationPrefix):
			m.positive = append(m.positive, tok[1:])
		case tok == negationPrefix || tok == negationPrefix+negationPrefix:
			m.positive = append(m.positive, tok)
		case strings.HasPrefix(tok, negationPrefix):
			m.negative = append(m.negative, tok[len(negationPrefix):])
		default:
			m.positive = append(m.positive, tok)
		}
	}
	for i := range m.positive {
		m.positive[i] = strings.ToLower(m.positive[i])
	}
	for i := range m.negative {
		m.negative[i] = strings.ToLower(m.negative[i])
	}
	return m
}

func (m matcher) match(s string) bool {
	s = strings.ToLower(s)
	for _, t := range m.negative {
		if strings.Contains(s, t) {
			return false
		}
	}
	for _, t := range m.positive {
		if !strings.Contains(s, t) {
			return false
		}
	}
	return true
}
