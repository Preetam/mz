package workspace

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Preetam/mz"
)

// Directory grants independent read and write capabilities. The host owns
// the roots and closes them after all sessions finish. A nil root denies access.
// Prefixes are optional virtual mount points, e.g. "reports" for /reports.
type Directory struct {
	Reader, Writer          *os.Root
	ReadPrefix, WritePrefix string
}

func resolve(ctx context.Context, root *os.Root, prefix, name string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if root == nil || !fs.ValidPath(name) {
		return "", fs.ErrPermission
	}
	if prefix != "" {
		if name == prefix {
			return ".", nil
		}
		var ok bool
		name, ok = strings.CutPrefix(name, prefix+"/")
		if !ok {
			return "", fs.ErrPermission
		}
	}
	return filepath.Localize(name)
}

// Open returns an ordinary *os.File. Only the three workspace modes are valid.
func (d Directory) Open(ctx context.Context, name string, flags int) (mz.File, error) {
	switch flags {
	case os.O_RDONLY:
		return d.openReader(ctx, name, false)
	case mz.CreateFile, mz.AppendFile:
		p, err := d.target(ctx, name)
		if err != nil {
			return nil, err
		}
		return d.Writer.OpenFile(p, flags, 0600)
	default:
		return nil, fs.ErrInvalid
	}
}

// Reject devices and pipes before opening them. Directory handles are used
// for metadata and listing only.
func (d Directory) openReader(ctx context.Context, name string, directoryOnly bool) (*os.File, error) {
	if name == "." && d.ReadPrefix != "" {
		name = d.ReadPrefix
	}
	p, err := resolve(ctx, d.Reader, d.ReadPrefix, name)
	if err != nil {
		return nil, err
	}
	st, err := d.Reader.Stat(p)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() && (directoryOnly || !st.Mode().IsRegular()) {
		return nil, fs.ErrInvalid
	}
	return d.Reader.Open(p)
}

func (d Directory) List(ctx context.Context, name string, maxEntries int) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if name == "." && d.Reader != nil && d.ReadPrefix != "" {
		return []string{d.ReadPrefix}, nil
	}
	f, err := d.openReader(ctx, name, true)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	names, err := f.Readdirnames(maxEntries + 1)
	if len(names) > maxEntries {
		return nil, mz.ErrWorkspaceLimit
	}
	if err == io.EOF {
		err = nil
	}
	return names, err
}

func (d Directory) target(ctx context.Context, name string) (string, error) {
	p, err := resolve(ctx, d.Writer, d.WritePrefix, name)
	if err != nil {
		return "", err
	}
	st, err := d.Writer.Lstat(p)
	if err == nil && !st.Mode().IsRegular() {
		return "", fs.ErrInvalid
	}
	if errors.Is(err, fs.ErrNotExist) {
		err = d.Writer.MkdirAll(filepath.Dir(p), 0700)
	}
	return p, err
}

func (d Directory) Rename(ctx context.Context, from, to string) error {
	p, err := d.source(ctx, from)
	if err != nil {
		return err
	}
	q, err := d.target(ctx, to)
	if err != nil {
		return err
	}
	return d.Writer.Rename(p, q)
}

func (d Directory) Remove(ctx context.Context, name string) error {
	p, err := d.source(ctx, name)
	if err != nil {
		return err
	}
	return d.Writer.Remove(p)
}

func (d Directory) source(ctx context.Context, name string) (string, error) {
	p, err := resolve(ctx, d.Writer, d.WritePrefix, name)
	if err != nil {
		return "", err
	}
	st, err := d.Writer.Lstat(p)
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() {
		return "", fs.ErrInvalid
	}
	return p, nil
}
