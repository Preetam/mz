package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	_ "time/tzdata" // Support systems without a zone database.

	"github.com/Preetam/mz"
	"github.com/Preetam/mz/workspace"
)

const maxSource = 1 << 20
const usage = "usage: mz repl | mz eval 'expression' | mz run file.mz  [flags after command: --allow-read=DIR --allow-write=DIR --max-steps=N --max-string=N]"

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type shell struct {
	rt          *mz.Runtime
	session     *mz.Session
	out, diag   io.Writer
	interactive bool
}

type command struct {
	name, argument    string
	readDir, writeDir string
	config            mz.Config
}

func run(ctx context.Context, args []string, in io.Reader, out, diag io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	cmd, argv := args[0], args[1:]
	if cmd == "--help" || cmd == "-h" {
		_, err := fmt.Fprintln(out, usage)
		return err
	}
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	flags.SetOutput(diag)
	c := command{name: cmd}
	c.config.MaxSource = maxSource
	flags.IntVar(&c.config.MaxSteps, "max-steps", 0, "evaluation budget (default 1000000)")
	flags.IntVar(&c.config.MaxString, "max-string", 0, "bytes per string or CSV record (default 1048576)")
	flags.StringVar(&c.readDir, "allow-read", "", "read from a local directory")
	flags.StringVar(&c.writeDir, "allow-write", "", "write and remove files in a local directory")
	if cmd == "eval" {
		argv = evalArgs(argv)
	}
	if err := flags.Parse(argv); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if c.config.MaxSteps < 0 || c.config.MaxString < 0 {
		return errors.New("limits must be nonnegative")
	}
	switch cmd {
	case "repl":
		if flags.NArg() != 0 {
			return errors.New(usage)
		}
	case "run", "eval":
		if flags.NArg() != 1 {
			return errors.New(usage)
		}
	default:
		return errors.New(usage)
	}
	c.argument = flags.Arg(0)
	return c.execute(ctx, in, out, diag)
}

// A negative literal is an expression, even after permission flags. Respect
// an explicit flag terminator and leave the caller's argument slice intact.
func evalArgs(args []string) []string {
	if len(args) == 0 || slices.Contains(args, "--") {
		return args
	}
	last := args[len(args)-1]
	if len(last) > 1 && last[0] == '-' && last[1] >= '0' && last[1] <= '9' {
		return append(slices.Clone(args[:len(args)-1]), "--", last)
	}
	return args
}

func (c command) execute(ctx context.Context, in io.Reader, out, diag io.Writer) error {
	c.config.Workspace = &workspace.Memory{}
	sourcePrefix := ""
	if c.readDir != "" || c.writeDir != "" {
		reader, rp, err := mount(c.readDir)
		if err != nil {
			return err
		}
		if reader != nil {
			defer reader.Close()
		}
		writer, wp, err := mount(c.writeDir)
		if err != nil {
			return err
		}
		if writer != nil {
			defer writer.Close()
		}
		if reader != nil && writer != nil && rp == wp && !sameDirectory(reader, writer) {
			return errors.New("read and write mounts collide")
		}
		sourcePrefix = rp
		c.config.Workspace = workspace.Directory{Reader: reader, Writer: writer, ReadPrefix: rp, WritePrefix: wp}
	}
	rt := mz.New(c.config)
	sh := shell{rt: rt, session: rt.NewSession(), out: out, diag: diag}
	defer func() { sh.session.Close() }()
	switch c.name {
	case "eval":
		return sh.eval(ctx, "", c.argument)
	case "run":
		return sh.runScript(ctx, c.argument, c.readDir, sourcePrefix)
	default:
		return sh.repl(ctx, in)
	}
}

func (sh *shell) runScript(ctx context.Context, filename, readDir, prefix string) error {
	f, err := os.Open(filename)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSource+1))
	if err != nil {
		return err
	}
	return sh.eval(ctx, scriptName(filename, readDir, prefix), string(data))
}

func (sh *shell) eval(parent context.Context, name, src string) error {
	ctx, stop := signal.NotifyContext(parent, os.Interrupt)
	defer stop()
	r, err := sh.session.EvalSource(ctx, name, src)
	if _, e := io.WriteString(sh.out, r.Output); e != nil {
		return e
	}
	if err != nil {
		return sourceError(err, name, src)
	}
	display, err := sh.rt.Format(ctx, r.Value)
	if err != nil {
		return err
	}
	if sh.interactive && len(display) > 72 && strings.ContainsAny(display[:1], "[{") {
		var buf bytes.Buffer
		if json.Indent(&buf, []byte(display), "", "  ") == nil {
			display = buf.String()
		}
	}
	_, err = fmt.Fprintln(sh.out, display)
	return err
}

func sourceError(err error, name, src string) error {
	var loc *mz.Error
	if !errors.As(err, &loc) || loc.Incomplete || loc.File != name || loc.Line < 1 || loc.Column < 1 {
		return err
	}
	lineNumber := 0
	for line := range strings.SplitSeq(src, "\n") {
		lineNumber++
		if lineNumber == loc.Line {
			if loc.Column > len(line)+1 {
				return err
			}
			return fmt.Errorf("%w\n%s\n%s^", err, line, strings.Repeat(" ", loc.Column-1))
		}
	}
	return err
}
