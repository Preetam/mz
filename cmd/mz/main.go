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
	"path/filepath"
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

// Mount each explicitly granted directory by basename. Only "." mounts
// at the virtual root. Paths never imply access to a parent directory.
func mount(dir string) (*os.Root, string, error) {
	if dir == "" {
		return nil, "", nil
	}
	prefix := filepath.Base(dir)
	if filepath.Clean(dir) == "." {
		prefix = ""
	} else if prefix == ".." || prefix == string(filepath.Separator) {
		return nil, "", errors.New("use a named directory or .")
	}
	root, err := os.OpenRoot(dir)
	return root, prefix, err
}

func run(ctx context.Context, args []string, in io.Reader, out, diag io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	cmd := args[0]
	if cmd == "--help" || cmd == "-h" {
		_, err := fmt.Fprintln(out, usage)
		return err
	}
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	flags.SetOutput(diag)
	steps := flags.Int("max-steps", 0, "evaluation budget (default 1000000)")
	stringBytes := flags.Int("max-string", 0, "bytes per string or CSV record (default 1048576)")
	read := flags.String("allow-read", "", "read from a local directory")
	write := flags.String("allow-write", "", "write and remove files in a local directory")
	argv := args[1:]
	// Treat a negative literal as the program, even after permission flags.
	if cmd == "eval" && len(argv) > 0 {
		last := argv[len(argv)-1]
		if len(last) > 1 && last[0] == '-' && last[1] >= '0' && last[1] <= '9' {
			argv = append(slices.Clone(argv[:len(argv)-1]), "--", last)
		}
	}
	if err := flags.Parse(argv); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *steps < 0 || *stringBytes < 0 {
		return errors.New("limits must be nonnegative")
	}
	args = flags.Args()
	if !(cmd == "repl" && len(args) == 0 || (cmd == "eval" || cmd == "run") && len(args) == 1) {
		return errors.New(usage)
	}
	var ws mz.Workspace = &workspace.Memory{}
	sourcePrefix := ""
	if *read != "" || *write != "" {
		reader, rp, err := mount(*read)
		if err != nil {
			return err
		}
		if reader != nil {
			defer reader.Close()
		}
		writer, wp, err := mount(*write)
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
		ws = workspace.Directory{Reader: reader, Writer: writer, ReadPrefix: rp, WritePrefix: wp}
	}
	rt := mz.New(mz.Config{MaxSteps: *steps, MaxString: *stringBytes, MaxSource: maxSource, Workspace: ws})
	sh := shell{rt: rt, session: rt.NewSession(), out: out, diag: diag}
	defer func() { sh.session.Close() }()
	switch cmd {
	case "eval":
		return sh.eval(ctx, "", args[0])
	case "run":
		f, err := os.Open(args[0])
		if err != nil {
			return err
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, maxSource+1))
		if err != nil {
			return err
		}
		// Reading the entry script grants no access to its siblings.
		name := filepath.Base(args[0])
		if *read != "" {
			dir, _ := filepath.Abs(*read)
			file, _ := filepath.Abs(args[0])
			if rel, err := filepath.Rel(dir, file); err == nil && filepath.IsLocal(rel) {
				name = filepath.ToSlash(filepath.Join(sourcePrefix, rel))
			}
		}
		return sh.eval(ctx, name, string(data))
	default:
		return sh.repl(ctx, in)
	}
}

func sameDirectory(a, b *os.Root) bool {
	x, err := a.Stat(".")
	if err != nil {
		return false
	}
	y, err := b.Stat(".")
	return err == nil && os.SameFile(x, y)
}

func (sh *shell) eval(parent context.Context, name, src string) error {
	ctx, stop := signal.NotifyContext(parent, os.Interrupt)
	defer stop()
	r, err := sh.session.EvalSource(ctx, name, src)
	if _, e := io.WriteString(sh.out, r.Output); e != nil {
		return e
	}
	if err != nil {
		var loc *mz.Error
		if errors.As(err, &loc) && !loc.Incomplete && loc.File == name && loc.Line > 0 && loc.Column > 0 {
			n := loc.Line
			for line := range strings.SplitSeq(src, "\n") {
				if n == 1 && loc.Column <= len(line)+1 {
					return fmt.Errorf("%w\n%s\n%s^", err, line, strings.Repeat(" ", loc.Column-1))
				}
				n--
			}
		}
		return err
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
