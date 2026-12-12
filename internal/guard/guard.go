// Package guard decides whether a shell command an agent wants to run is a
// plain fradar invocation.
//
// Prefix allow-lists such as "Bash(fradar:*)" are not enough: agent harnesses
// tend to reject `fradar x; cmd` but still run `fradar $(cmd)`, so a prompt
// injection in a post could execute anything. Check accepts only:
//
//   - one line `fradar [--pretty] <command> …` with command in Commands, and
//     no shell expansion, substitution, redirection, pipes, lists or globbing
//     outside single quotes; or
//   - `fradar [--pretty] apply [--dry-run] <<'DELIM'` followed by a body and a
//     final DELIM line, with a quoted delimiter (so the body is never
//     expanded) that does not appear earlier in the body.
//
// The head is matched on the raw text, so the global flags that choose the
// server or the config file (--url, --config, in any spelling or quoting)
// are refused. Flags after the command are safe: global flag parsing stops at
// the first non-flag argument, and no command parses --url or --config itself.
package guard

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Commands are the fradar commands an agent may run.
var Commands = []string{
	"guide", "pending", "show", "apply", "taxonomy", "block", "sources",
	"health", "unread-ids", "version", "help",
}

var (
	lineHead    = regexp.MustCompile(`^fradar(?: --pretty)?(?: (?:` + alternation(Commands) + `)(?: |$)|$)`)
	heredocHead = regexp.MustCompile(`^fradar(?: --pretty)? apply(?: --dry-run)? <<'([A-Za-z_][A-Za-z0-9_]*)'$`)
)

func alternation(words []string) string {
	q := make([]string, len(words))
	for i, w := range words {
		q[i] = regexp.QuoteMeta(w)
	}
	return strings.Join(q, "|")
}

// Check returns nil if cmd is safe to run, or an error explaining the refusal.
func Check(cmd string) error {
	cmd = strings.TrimRight(cmd, "\n\r\t ")
	lines := strings.Split(cmd, "\n")
	first := strings.TrimSpace(strings.TrimRight(lines[0], "\r"))
	if len(lines) == 1 {
		return checkLine(first)
	}
	m := heredocHead.FindStringSubmatch(first)
	if m == nil {
		return errors.New("multi-line commands are only allowed as: fradar apply <<'EOF' … EOF (quoted delimiter)")
	}
	delim := m[1]
	body := lines[1:]
	last := strings.TrimRight(body[len(body)-1], "\r")
	if last != delim {
		return fmt.Errorf("the heredoc must end with a line containing only %s", delim)
	}
	for i, l := range body[:len(body)-1] {
		if strings.TrimSpace(l) == delim {
			return fmt.Errorf("the delimiter %s appears early (body line %d); nothing may follow the heredoc", delim, i+1)
		}
	}
	return nil
}

func checkLine(s string) error {
	if !lineHead.MatchString(s) {
		return fmt.Errorf("only `fradar [--pretty] <command> …` is allowed, with command one of %s; other global flags are refused", strings.Join(Commands, ", "))
	}
	const (
		plain = iota
		single
		double
	)
	state := plain
	for _, r := range s {
		switch state {
		case plain:
			switch r {
			case '\'':
				state = single
			case '"':
				state = double
			case '$', '`', ';', '|', '&', '>', '<', '(', ')', '\\', '{', '}', '*', '?', '[', ']', '~', '!', '\r', '\n':
				return fmt.Errorf("character %q is not allowed outside single quotes", r)
			}
		case single:
			if r == '\'' {
				state = plain
			}
		case double:
			switch r {
			case '"':
				state = plain
			case '$', '`', '\\', '!':
				return fmt.Errorf("character %q is not allowed inside double quotes; use single quotes", r)
			}
		}
	}
	if state != plain {
		return errors.New("unterminated quote")
	}
	return nil
}
