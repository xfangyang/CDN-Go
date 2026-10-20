package oss

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	appCrypto "cdn-go/pkg/crypto"
)

// LocalStore 用 Root 的受限目录操作防止并发路径替换逃逸到存储根目录外。
type DataSigner interface {
	SignData(string) (string, error)
	VerifyData(string, string) bool
}

type LocalStore struct {
	root   *os.Root
	signer DataSigner
}

type legacyFileSigner struct{}

func (legacyFileSigner) SignData(data string) (string, error) { return appCrypto.SignData(data) }
func (legacyFileSigner) VerifyData(data, signature string) bool {
	return appCrypto.VerifyData(data, signature)
}

const (
	maxObjectPathBytes = 4096
	maxPathDecodeDepth = 8
)

func NewLocalStore(rootDir string, signers ...DataSigner) (*LocalStore, error) {
	var signer DataSigner = legacyFileSigner{}
	if len(signers) > 1 {
		return nil, errors.New("one file URL signer is required")
	}
	if len(signers) == 1 {
		if signers[0] == nil {
			return nil, errors.New("file URL signer is unavailable")
		}
		signer = signers[0]
	}
	if rootDir == "" {
		rootDir = DefaultRootDir
	}
	if err := os.MkdirAll(rootDir, 0o750); err != nil {
		return nil, err
	}
	st, err := os.Lstat(rootDir)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("storage root must be a directory, not a symbolic link")
	}
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return nil, err
	}
	return &LocalStore{root: root, signer: signer}, nil
}

func (s *LocalStore) Close() error { return s.root.Close() }

func objectPath(bucket, key string) (string, error) {
	if len(bucket)+1+len(key) > maxObjectPathBytes {
		return "", errors.New("storage path exceeds length limit")
	}
	if bucket == "" || strings.ContainsAny(bucket, "/\\") || key == "" {
		return "", errors.New("invalid storage object")
	}
	for index, part := range []string{bucket, key} {
		for depth := 0; ; depth++ {
			if index == 0 && strings.Contains(part, "/") {
				return "", errors.New("invalid storage bucket")
			}
			if strings.ContainsAny(part, "\\\x00") || strings.HasPrefix(part, "/") || (len(part) >= 2 && part[1] == ':') {
				return "", errors.New("invalid storage path")
			}
			for _, segment := range strings.Split(part, "/") {
				if segment == "" || segment == "." || segment == ".." {
					return "", errors.New("invalid storage path segment")
				}
				for _, r := range segment {
					if r < 32 || r == 127 {
						return "", errors.New("invalid storage path character")
					}
				}
			}
			if !strings.Contains(part, "%") {
				break
			}
			if depth >= maxPathDecodeDepth {
				return "", errors.New("storage path exceeds decoding limit")
			}
			decoded, err := url.PathUnescape(part)
			if err != nil {
				return "", errors.New("invalid encoded storage path")
			}
			part = decoded
		}
	}
	return bucket + "/" + key, nil
}

// rejectSymlinks 拒绝任一级已有符号链接；Root 同时防住检查与操作之间的越界竞态。
func (s *LocalStore) rejectSymlinks(name string) error {
	parts := strings.Split(name, "/")
	for i := range parts {
		st, err := s.root.Lstat(filepath.FromSlash(strings.Join(parts[:i+1], "/")))
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return errors.New("symbolic links are not allowed in storage paths")
		}
	}
	return nil
}

func (s *LocalStore) UploadFile(ctx context.Context, bucket, key, _ string, content []byte) (info ObjectInfo, storagePath, downloadURL string, err error) {
	if err = ctx.Err(); err != nil {
		return
	}
	if len(content) == 0 || int64(len(content)) > MaxUploadSize {
		err = errors.New("invalid upload size")
		return
	}
	realMime, ext := DetectFileType(content)
	if !IsAllowedMimeType(realMime) {
		err = errors.New("unsupported file content type")
		return
	}
	mimeType := realMime
	if bucket == "" {
		bucket = ContentTypeToBucketName(mimeType)
	}
	if key == "" {
		key = GenerateObjectName("", content, ext, GenerateFileNameTypeUUID)
	}
	name, err := objectPath(bucket, key)
	if err != nil {
		return
	}
	if err = s.rejectSymlinks(name); err != nil {
		return
	}
	downloadURL, err = s.SignedURL(ctx, bucket, key, MediaURLTTL)
	if err != nil {
		return
	}
	dir := path.Dir(name)
	if err = s.root.MkdirAll(filepath.FromSlash(dir), 0o750); err != nil {
		return
	}
	if err = s.rejectSymlinks(name); err != nil {
		return
	}
	tempName := path.Join(dir, ".upload-"+rand.Text())
	f, err := s.root.OpenFile(filepath.FromSlash(tempName), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return
	}
	defer func() {
		if removeErr := s.root.Remove(filepath.FromSlash(tempName)); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}()
	_, writeErr := f.Write(content)
	var syncErr error
	if writeErr == nil {
		syncErr = f.Sync()
	}
	err = errors.Join(writeErr, syncErr, f.Close(), ctx.Err())
	if err != nil {
		return
	}
	if err = s.rejectSymlinks(name); err != nil {
		return
	}
	if err = s.root.Rename(filepath.FromSlash(tempName), filepath.FromSlash(name)); err != nil {
		return
	}
	sum := sha256.Sum256(content)
	info = ObjectInfo{Bucket: bucket, Key: key, Size: int64(len(content)), ContentType: mimeType, Checksum: hex.EncodeToString(sum[:]), ModifiedAt: time.Now()}
	storagePath = "/" + name
	return
}

func (s *LocalStore) Open(ctx context.Context, bucket, key string) (io.ReadSeekCloser, ObjectInfo, error) {
	var info ObjectInfo
	if err := ctx.Err(); err != nil {
		return nil, info, err
	}
	name, err := objectPath(bucket, key)
	if err != nil {
		return nil, info, err
	}
	if err = s.rejectSymlinks(name); err != nil {
		return nil, info, err
	}
	f, err := s.root.Open(filepath.FromSlash(name))
	if err != nil {
		return nil, info, err
	}
	failed := func(err error) (io.ReadSeekCloser, ObjectInfo, error) { return nil, info, errors.Join(err, f.Close()) }
	st, err := f.Stat()
	if err != nil {
		return failed(err)
	}
	if !st.Mode().IsRegular() {
		return failed(errors.New("storage object is not a regular file"))
	}
	if st.Size() > MaxDownloadSize {
		return failed(errors.New("storage object exceeds download size limit"))
	}
	prefix := make([]byte, 512)
	n, err := f.Read(prefix)
	if err != nil && !errors.Is(err, io.EOF) {
		return failed(err)
	}
	mimeType, _ := DetectFileType(prefix[:n])
	if mimeType == "" {
		mimeType = DefaultContentType
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return failed(err)
	}
	info = ObjectInfo{Bucket: bucket, Key: key, Size: st.Size(), ContentType: mimeType, ModifiedAt: st.ModTime()}
	return f, info, nil
}

func (s *LocalStore) DeleteFile(ctx context.Context, bucket, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	name, err := objectPath(bucket, key)
	if err != nil {
		return err
	}
	if err = s.rejectSymlinks(name); err != nil {
		return err
	}
	err = s.root.Remove(filepath.FromSlash(name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (s *LocalStore) SignedURL(ctx context.Context, bucket, key string, expiry time.Duration) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	name, err := objectPath(bucket, key)
	if err != nil {
		return "", err
	}
	if err = s.rejectSymlinks(name); err != nil {
		return "", err
	}
	if expiry <= 0 {
		return "", errors.New("signed URL expiry must be positive")
	}
	storagePath := "/" + name
	expires := strconv.FormatInt(time.Now().Add(expiry).Unix(), 10)
	sig, err := s.signer.SignData(storagePath + "|" + expires)
	if err != nil {
		return "", fmt.Errorf("sign file URL: %w", err)
	}
	query := url.Values{"path": {storagePath}, "expires": {expires}, "sig": {sig}}
	return "/api/admin/v1/file/image?" + query.Encode(), nil
}

// VerifySignedPath 验证凭证后解析规范对象路径，禁止过期、篡改及越界路径。
func VerifySignedPath(storagePath, expires, sig string) (bucket, key string, err error) {
	return verifySignedPath(legacyFileSigner{}, storagePath, expires, sig)
}

func (s *LocalStore) VerifySignedPath(storagePath, expires, sig string) (bucket, key string, err error) {
	return verifySignedPath(s.signer, storagePath, expires, sig)
}

func verifySignedPath(signer DataSigner, storagePath, expires, sig string) (bucket, key string, err error) {
	expiry, parseErr := strconv.ParseInt(expires, 10, 64)
	if parseErr != nil || expiry <= time.Now().Unix() {
		return "", "", errors.New("file URL expired")
	}
	if !signer.VerifyData(storagePath+"|"+expires, sig) {
		return "", "", errors.New("invalid file signature")
	}
	parts := strings.SplitN(strings.TrimPrefix(storagePath, "/"), "/", 2)
	if len(parts) != 2 {
		return "", "", errors.New("invalid signed file path")
	}
	name, pathErr := objectPath(parts[0], parts[1])
	if pathErr != nil || storagePath != "/"+name {
		return "", "", errors.New("invalid signed file path")
	}
	return parts[0], parts[1], nil
}
