package media

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
)

type cancelReader struct {
	ctx context.Context
	in  io.Reader
}

func (r cancelReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.in.Read(p)
}

func publishNewFile(ctx context.Context, src, dst string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// The temp file is on the output volume. Linking publishes it without
	// rewriting its contents, and does not replace an existing target.
	if err := os.Link(src, dst); err == nil || errors.Is(err, fs.ErrExist) {
		return err
	}
	// Filesystems without hard-link support still get no-overwrite semantics.
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	// Rename can replace an existing file. Reserve the final name exclusively,
	// including when another invocation has won the race to create it.
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, cancelReader{ctx: ctx, in: in})
	err = errors.Join(copyErr, out.Close(), ctx.Err())
	if err != nil {
		return errors.Join(err, os.Remove(dst))
	}
	return nil
}
