package data

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"cdn-go/app/license/service/internal/biz"
	"cdn-go/pkg/licenseproto"
)

// ReleaseStorage 只写服务端随机目录；包不经过媒体 MIME 白名单或全局签名 URL。
// Release storage is isolated from user media and never accepts client storage paths.
type ReleaseStorage struct {
	root     *os.Root
	MaxBytes int64
}

func NewReleaseStorage(path string, maxBytes int64) (*ReleaseStorage, error) {
	if path == "" || maxBytes <= 0 {
		return nil, fmt.Errorf("release directory and positive size limit required")
	}
	if err := os.MkdirAll(path, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("release root must be a directory, not a symlink")
	}
	r, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	return &ReleaseStorage{r, maxBytes}, nil
}
func (s *ReleaseStorage) Close() error { return s.root.Close() }

type contextReader struct {
	ctx context.Context
	io.Reader
}

func (r contextReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(b)
}
func (s *ReleaseStorage) Stage(ctx context.Context, m licenseproto.ReleaseManifest, files biz.ReleaseUpload) (_ map[string]string, _ func() error, err error) {
	var total int64
	for _, f := range m.Files {
		if f.Size > s.MaxBytes-total {
			return nil, nil, biz.AdminError("INVALID_REQUEST")
		}
		total += f.Size
	}
	dir := "release-" + rand.Text()
	if err = s.root.Mkdir(dir, 0700); err != nil {
		return nil, nil, err
	}
	paths := map[string]string{}
	remove := func() error { return s.root.RemoveAll(dir) }
	defer func() {
		if err != nil {
			err = errors.Join(err, remove())
		}
	}()
	for _, f := range m.Files {
		path := dir + "/" + f.Name
		if !licenseproto.ValidReleaseName(f.Name) {
			return nil, nil, biz.AdminError("INVALID_REQUEST")
		}
		source, e := files.Open(f.Name)
		if e != nil {
			return nil, nil, e
		}
		out, e := s.root.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return nil, nil, errors.Join(e, source.Close())
		}
		h := sha256.New()
		n, writeErr := io.Copy(io.MultiWriter(out, h), io.LimitReader(contextReader{ctx, source}, f.Size+1))
		e = errors.Join(writeErr, source.Close(), out.Sync(), out.Close(), ctx.Err())
		if e != nil {
			return nil, nil, e
		}
		if n != f.Size || hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
			return nil, nil, biz.AdminError("INVALID_REQUEST")
		}
		if e = s.root.Chmod(path, 0400); e != nil {
			return nil, nil, e
		}
		paths[f.Name] = path
	}
	directory, e := s.root.Open(dir)
	if e != nil {
		return nil, nil, e
	}
	if e = errors.Join(directory.Sync(), directory.Close()); e != nil {
		return nil, nil, e
	}
	parent, e := s.root.Open(".")
	if e != nil {
		return nil, nil, e
	}
	if e = errors.Join(parent.Sync(), parent.Close()); e != nil {
		return nil, nil, e
	}
	return paths, remove, nil
}
func (s *ReleaseStorage) Open(ctx context.Context, path string, expected licenseproto.ReleaseFile) (_ io.ReadSeekCloser, err error) {
	parts := strings.Split(path, "/")
	if len(parts) != 2 || !strings.HasPrefix(parts[0], "release-") || !licenseproto.ValidReleaseName(parts[0]) || parts[1] != expected.Name || !licenseproto.ValidReleaseName(parts[1]) {
		return nil, biz.AdminError("UNAVAILABLE")
	}
	for _, name := range []string{parts[0], path} {
		st, e := s.root.Lstat(name)
		if e != nil {
			return nil, e
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return nil, biz.AdminError("UNAVAILABLE")
		}
	}
	f, err := s.root.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, f.Close())
		}
	}()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() != expected.Size || st.Size() > s.MaxBytes {
		return nil, biz.AdminError("UNAVAILABLE")
	}
	h := sha256.New()
	if _, err = io.Copy(h, contextReader{ctx, f}); err != nil {
		return nil, err
	}
	if hex.EncodeToString(h.Sum(nil)) != expected.SHA256 {
		return nil, biz.AdminError("UNAVAILABLE")
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return f, nil
}
