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

func (d Directory) Read(ctx context.Context, name string, maxBytes int) (string, error) {
	p, err := resolve(ctx, d.Reader, d.ReadPrefix, name)
	if err != nil {
		return "", err
	}
	stat, err := d.Reader.Stat(p)
	if err != nil {
		return "", err
	}
	if !stat.Mode().IsRegular() {
		return "", fs.ErrInvalid
	}
	if stat.Size() > int64(maxBytes) {
		return "", mz.ErrWorkspaceLimit
	}
	f, err := d.Reader.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(maxBytes)+1))
	if len(b) > maxBytes {
		return "", mz.ErrWorkspaceLimit
	}
	return string(b), err
}

func (d Directory) List(ctx context.Context, name string, maxEntries int) ([]string, error) {
	if name == "." && d.Reader != nil && d.ReadPrefix != "" {
		return []string{d.ReadPrefix}, nil
	}
	p, err := resolve(ctx, d.Reader, d.ReadPrefix, name)
	if err != nil {
		return nil, err
	}
	f, err := d.Reader.Open(p)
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

func (d Directory) Write(ctx context.Context, name, text string) error {
	p, err := resolve(ctx, d.Writer, d.WritePrefix, name)
	if err != nil {
		return err
	}
	st, err := d.Writer.Lstat(p)
	if err == nil && !st.Mode().IsRegular() {
		return fs.ErrInvalid
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := d.Writer.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}

func (d Directory) Remove(ctx context.Context, name string) error {
	p, err := resolve(ctx, d.Writer, d.WritePrefix, name)
	if err != nil {
		return err
	}
	st, err := d.Writer.Lstat(p)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return fs.ErrInvalid
	}
	return d.Writer.Remove(p)
}
