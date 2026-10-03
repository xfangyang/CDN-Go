package oss

import (
	"context"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	appCrypto "cdn-go/pkg/crypto"
	"github.com/stretchr/testify/require"
)

// M0-02: 超长路径与深层编码必须在有界工作量内拒绝，不能按输入深度反复扫描。
func TestLocalStore_PathValidationResourceLimits(t *testing.T) {
	for _, key := range []string{
		strings.Repeat("x", maxObjectPathBytes),
		"%" + strings.Repeat("25", 500000) + "2e/file.txt",
	} {
		_, err := objectPath("docs", key)
		require.ErrorContains(t, err, "length limit")
	}
	_, err := objectPath(strings.Repeat("b", maxObjectPathBytes), "file.txt")
	require.ErrorContains(t, err, "length limit")
	// 多一层编码仍很短，必须由深度限制独立拒绝。
	_, err = objectPath("docs", "%"+strings.Repeat("25", maxPathDecodeDepth)+"61.txt")
	require.ErrorContains(t, err, "decoding limit")
	_, err = objectPath("%"+strings.Repeat("25", maxPathDecodeDepth)+"61", "file.txt")
	require.ErrorContains(t, err, "decoding limit")
	_, err = objectPath("docs", "%"+strings.Repeat("25", maxPathDecodeDepth-1)+"61.txt")
	require.NoError(t, err, "恰好八层且解码后无危险路径的输入仍可接受")
}

func newLocalStoreForTest(t *testing.T) (*LocalStore, string) {
	t.Helper()
	require.NoError(t, appCrypto.InitGlobalEncryptor("fake-local-storage-test-signing-key", true))
	dir := t.TempDir()
	store, err := NewLocalStore(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	return store, dir
}

// M0-02: 本地上传完成后可读、签名下载及删除，无对象存储服务依赖。
func TestLocalStore_UploadReadSignDelete(t *testing.T) {
	store, dir := newLocalStoreForTest(t)
	ctx := context.Background()
	content := []byte("fake local storage fixture")
	info, stored, download, err := store.UploadFile(ctx, "docs", "nested/file.txt", "text/plain", content)
	require.NoError(t, err)
	require.Equal(t, "/docs/nested/file.txt", stored)
	require.Equal(t, int64(len(content)), info.Size)
	require.NotEmpty(t, info.Checksum)
	address, err := url.Parse(download)
	require.NoError(t, err)
	require.Equal(t, "/api/admin/v1/file/image", address.Path, "M0-04: signed download uses the admin API prefix")
	query := address.Query()
	bucket, key, err := VerifySignedPath(query.Get("path"), query.Get("expires"), query.Get("sig"))
	require.NoError(t, err)
	reader, opened, err := store.Open(ctx, bucket, key)
	require.NoError(t, err)
	got, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	require.Equal(t, content, got)
	require.Equal(t, info.Size, opened.Size)
	require.Contains(t, opened.ContentType, "text/plain")
	entries, err := os.ReadDir(filepath.Join(dir, "docs", "nested"))
	require.NoError(t, err)
	require.Len(t, entries, 1, "临时上传文件必须被原子提交并清理")
	require.NoError(t, store.DeleteFile(ctx, bucket, key))
	_, _, err = store.Open(ctx, bucket, key)
	require.Error(t, err)
	require.NoError(t, store.DeleteFile(ctx, bucket, key), "与原对象删除相同，删除缺失对象为幂等操作")
}

// M0-02: 上传、读取、删除及签名均拒绝路径穿越和符号链接。
func TestLocalStore_RejectsTraversalAndSymlinks(t *testing.T) {
	store, dir := newLocalStoreForTest(t)
	ctx := context.Background()
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "fixture.txt"), []byte("untouched outside fixture"), 0o600))
	require.NoError(t, os.Symlink(outside, filepath.Join(dir, "linked")))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "docs"), 0o750))
	require.NoError(t, os.Symlink(filepath.Join(outside, "fixture.txt"), filepath.Join(dir, "docs", "linked.txt")))
	for _, test := range []struct{ bucket, key string }{
		{"..", "fixture.txt"}, {"/docs", "a.txt"}, {"a/b", "a.txt"}, {"docs", "../fixture.txt"},
		{"docs", "/fixture.txt"}, {"docs", "a/../../fixture.txt"}, {"docs", "a\\fixture.txt"},
		{"docs", "%2e%2e/fixture.txt"}, {"docs", "%252e%252e/fixture.txt"},
		{"docs", "nested/%2e%2e/fixture.txt"}, {"docs", "%2ffixture.txt"},
		{"docs", "nested/%5cfixture.txt"}, {"%2e%2e", "fixture.txt"},
		{"docs%2fnested", "fixture.txt"},
		{"C:", "fixture.txt"}, {"docs", "C:/fixture.txt"},
		{"linked", "fixture.txt"}, {"docs", "linked.txt"},
	} {
		t.Run(test.bucket+"/"+test.key, func(t *testing.T) {
			_, _, _, err := store.UploadFile(ctx, test.bucket, test.key, "text/plain", []byte("must not write"))
			require.Error(t, err)
			_, _, err = store.Open(ctx, test.bucket, test.key)
			require.Error(t, err)
			require.Error(t, store.DeleteFile(ctx, test.bucket, test.key))
			_, err = store.SignedURL(ctx, test.bucket, test.key, time.Hour)
			require.Error(t, err)
		})
	}
	got, err := os.ReadFile(filepath.Join(outside, "fixture.txt"))
	require.NoError(t, err)
	require.Equal(t, "untouched outside fixture", string(got))
	_, err = NewLocalStore(filepath.Join(dir, "linked"))
	require.Error(t, err)
}

// M0-02: 过期、篡改或带有效签名的越界对象路径均不可读取。
func TestLocalStore_SignatureValidation(t *testing.T) {
	store, _ := newLocalStoreForTest(t)
	address, err := store.SignedURL(context.Background(), "docs", "fixture.txt", time.Hour)
	require.NoError(t, err)
	u, err := url.Parse(address)
	require.NoError(t, err)
	q := u.Query()
	_, _, err = VerifySignedPath(q.Get("path"), q.Get("expires"), "fake-tampered-signature")
	require.Error(t, err)
	_, _, err = VerifySignedPath("/docs/different.txt", q.Get("expires"), q.Get("sig"))
	require.Error(t, err)
	for _, test := range []struct {
		path   string
		expiry int64
	}{
		{"/docs/fixture.txt", time.Now().Add(-time.Second).Unix()},
		{"/docs/../fixture.txt", time.Now().Add(time.Hour).Unix()},
	} {
		expires := strconv.FormatInt(test.expiry, 10)
		sig, signErr := appCrypto.SignData(test.path + "|" + expires)
		require.NoError(t, signErr)
		_, _, err = VerifySignedPath(test.path, expires, sig)
		require.Error(t, err)
	}
}

// M0-02: 失败上传不留下临时文件，也不覆盖已有对象。
func TestLocalStore_FailedUploadPreservesExistingObject(t *testing.T) {
	store, dir := newLocalStoreForTest(t)
	ctx := context.Background()
	_, _, _, err := store.UploadFile(ctx, "docs", "file.txt", "text/plain", []byte("original"))
	require.NoError(t, err)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, _, _, err = store.UploadFile(cancelled, "docs", "file.txt", "text/plain", []byte("new"))
	require.Error(t, err)
	_, _, _, err = store.UploadFile(ctx, "docs", "file.txt", "text/plain", []byte("<html><script>invalid</script></html>"))
	require.Error(t, err)
	got, err := os.ReadFile(filepath.Join(dir, "docs", "file.txt"))
	require.NoError(t, err)
	require.Equal(t, "original", string(got))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "docs", "existing-directory"), 0o750))
	_, _, _, err = store.UploadFile(ctx, "docs", "existing-directory", "text/plain", []byte("rename must fail"))
	require.Error(t, err)
	entries, err := os.ReadDir(filepath.Join(dir, "docs"))
	require.NoError(t, err)
	for _, entry := range entries {
		require.NotContains(t, entry.Name(), ".upload-")
	}
	_, _, _, err = store.UploadFile(ctx, "docs", "too-large.txt", "text/plain", make([]byte, MaxUploadSize+1))
	require.Error(t, err)
}
