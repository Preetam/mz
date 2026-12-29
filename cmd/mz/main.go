package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/Preetam/mz"
)

const maxSource = 1 << 20

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, in io.Reader, out, diagnostics io.Writer) error {
	rt := mz.New(mz.Config{MaxSource: maxSource})
	s := rt.NewSession()
	defer s.Close()
	eval := func(src string) error {
		r, err := s.Eval(ctx, src)
		fmt.Fprint(out, r.Output)
		if err != nil {
			return err
		}
		display, err := rt.Format(ctx, r.Value)
		if err == nil {
			fmt.Fprintln(out, display)
		}
		return err
	}
	if len(args) == 2 {
		switch args[0] {
		case "eval":
			return eval(args[1])
		case "run":
			f, err := os.Open(args[1])
			if err != nil {
				return err
			}
			defer f.Close()
			data, err := io.ReadAll(io.LimitReader(f, maxSource+1))
			if err != nil {
				return err
			}
			return eval(string(data))
		}
	}
	if len(args) != 1 || args[0] != "repl" {
		return errors.New("usage: mz repl | mz eval 'expression' | mz run file.mz")
	}
	scanner := bufio.NewScanner(in)
	scanner.Buffer(nil, maxSource+1)
	var src strings.Builder
	var pending error
	for {
		if src.Len() == 0 {
			fmt.Fprint(out, "mz> ")
		} else {
			fmt.Fprint(out, "... ")
		}
		if !scanner.Scan() {
			if err := scanner.Err(); err != nil {
				return err
			}
			return pending
		}
		if src.Len() == 0 && strings.TrimSpace(scanner.Text()) == "" {
			continue
		}
		src.WriteString(scanner.Text())
		src.WriteByte('\n')
		pending = eval(src.String())
		var loc *mz.Error
		if errors.As(pending, &loc) && loc.Incomplete {
			continue
		}
		if pending != nil {
			fmt.Fprintln(diagnostics, pending)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		pending = nil
		src.Reset()
	}
}
