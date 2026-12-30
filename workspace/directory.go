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

func (d Directory) Open(ctx context.Context, name string) (io.ReadCloser, error) {
	p, err := resolve(ctx, d.Reader, d.ReadPrefix, name)
	if err != nil {
		return nil, err
	}
	stat, err := d.Reader.Stat(p)
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() {
		return nil, fs.ErrInvalid
	}
	f, err := d.Reader.Open(p)
	if err != nil {
		return nil, err
	}
	// Do not chase new data when a callback appends to the input.
	return struct {
		io.Reader
		io.Closer
	}{io.LimitReader(f, stat.Size()), f}, nil
}

func (d Directory) Read(ctx context.Context, name string, maxBytes int) (string, error) {
	f, err := d.Open(ctx, name)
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
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if name == "." && d.Reader != nil && d.ReadPrefix != "" {
		return []string{d.ReadPrefix}, nil
	}
	p, err := resolve(ctx, d.Reader, d.ReadPrefix, name)
	if err != nil {
		return nil, err
	}
	st, err := d.Reader.Stat(p)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, fs.ErrInvalid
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
	return d.write(ctx, name, text, os.O_TRUNC)
}

func (d Directory) Append(ctx context.Context, name, text string) error {
	return d.write(ctx, name, text, os.O_APPEND)
}

func (d Directory) write(ctx context.Context, name, text string, mode int) error {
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
	// Create missing parents under the write grant, never through os.MkdirAll.
	if errors.Is(err, fs.ErrNotExist) {
		for i, r := range p {
			if r != filepath.Separator {
				continue
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := d.Writer.Mkdir(p[:i], 0700); err != nil && !errors.Is(err, fs.ErrExist) {
				return err
			}
		}
	}
	f, err := d.Writer.OpenFile(p, os.O_WRONLY|os.O_CREATE|mode, 0600)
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
