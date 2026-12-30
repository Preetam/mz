package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"

	"github.com/Preetam/mz"
	"github.com/chzyer/readline"
)

const commands = ":help :vars :reset :quit"

func (sh *shell) repl(ctx context.Context, in io.Reader) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(nil, maxSource+1)
	read := func(prompt string) (string, error) {
		if _, err := io.WriteString(sh.out, prompt); err != nil {
			return "", err
		}
		if scanner.Scan() {
			return scanner.Text(), nil
		}
		if err := scanner.Err(); err != nil {
			return "", err
		}
		return "", io.EOF
	}
	if in == os.Stdin && sh.out == os.Stdout && readline.DefaultIsTerminal() {
		sh.interactive = true
		rl, err := readline.NewEx(&readline.Config{AutoComplete: sh, Painter: sh, HistoryLimit: 300})
		if err != nil {
			return err
		}
		defer rl.Close()
		read = func(prompt string) (string, error) { rl.SetPrompt(prompt); return rl.Readline() }
	}
	var src strings.Builder
	var pending error
	for {
		prompt := "mz> "
		if src.Len() != 0 {
			prompt = "... "
		}
		line, err := read(prompt)
		if errors.Is(err, readline.ErrInterrupt) {
			src.Reset()
			pending = nil
			continue
		}
		if errors.Is(err, io.EOF) {
			return pending
		}
		if err != nil {
			return err
		}
		if src.Len() == 0 {
			switch strings.TrimSpace(line) {
			case "":
				continue
			case ":quit":
				return nil
			case ":help":
				if _, err := fmt.Fprintln(sh.out, commands, "  (help)  (examples)"); err != nil {
					return err
				}
				continue
			case ":reset":
				if err := sh.session.Close(); err != nil {
					return err
				}
				sh.session = sh.rt.NewSession()
				continue
			case ":vars":
				line = "(session.vars)"
			}
		}
		src.WriteString(line)
		src.WriteByte('\n')
		pending = sh.eval(ctx, "", src.String())
		var loc *mz.Error
		if errors.As(pending, &loc) && loc.Incomplete {
			continue
		}
		if pending != nil {
			if _, err := fmt.Fprintln(sh.diag, pending); err != nil {
				return err
			}
			if loc != nil && loc.File == "" {
				lines := strings.Split(src.String(), "\n")
				if loc.Line > 0 && loc.Line <= len(lines) && loc.Column > 0 {
					fmt.Fprintf(sh.diag, "%s\n%s^\n", lines[loc.Line-1], strings.Repeat(" ", loc.Column-1))
				}
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		src.Reset()
		pending = nil
	}
}

// Do supplies suffixes for the identifier immediately before the cursor.
func (sh *shell) Do(line []rune, pos int) ([][]rune, int) {
	start := pos
	for start > 0 && !unicode.IsSpace(line[start-1]) && !strings.ContainsRune("[](){},", line[start-1]) {
		start--
	}
	prefix := string(line[start:pos])
	names := append(sh.session.Names(), strings.Fields(commands+" define lambda let if do and or -> try catch with-resource run import")...)
	var out [][]rune
	for _, name := range names {
		if suffix, ok := strings.CutPrefix(name, prefix); ok {
			out = append(out, []rune(suffix))
		}
	}
	return out, pos - start
}

// Paint matches delimiters by color and skips brackets in strings and comments.
func (sh *shell) Paint(line []rune, _ int) []rune {
	var out []rune
	var stack []rune
	quoted, escaped, comment := false, false, false
	previous := 0
	for _, r := range line {
		color := 0
		switch {
		case comment || (!quoted && r == ';'):
			comment = true
			color = 90
		case quoted:
			color = 32
			if escaped {
				escaped = false
			} else if r == '\\' {
				escaped = true
			} else if r == '"' {
				quoted = false
			}
		case r == '"':
			quoted = true
			color = 32
		case strings.ContainsRune("([{", r):
			color = 34 + len(stack)%3
			stack = append(stack, r)
		case strings.ContainsRune(")]}", r):
			color = 31
			if n := len(stack); n > 0 && strings.IndexRune("([{", stack[n-1]) == strings.IndexRune(")]}", r) {
				stack = stack[:n-1]
				color = 34 + len(stack)%3
			}
		}
		if color != previous {
			out = append(out, []rune(fmt.Sprintf("\x1b[%dm", color))...)
			previous = color
		}
		out = append(out, r)
	}
	if previous != 0 {
		out = append(out, []rune("\x1b[0m")...)
	}
	return out
}
