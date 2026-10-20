package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/proto"

	storageV1 "cdn-go/api/gen/go/storage/service/v1"
	"cdn-go/app/admin/service/internal/service"
	"cdn-go/pkg/apicontract"
	appCrypto "cdn-go/pkg/crypto"
	"cdn-go/pkg/oss"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"
)

type fileTransferStub struct {
	uploads []*storageV1.UploadFileRequest
}

func (s *fileTransferStub) UploadFile(_ context.Context, in *storageV1.UploadFileRequest) (*storageV1.UploadFileResponse, error) {
	s.uploads = append(s.uploads, proto.Clone(in).(*storageV1.UploadFileRequest))
	return &storageV1.UploadFileResponse{ObjectName: trans.Ptr("images/test.txt")}, nil
}

func (*fileTransferStub) DownloadFile(context.Context, *storageV1.DownloadFileRequest) (*storageV1.DownloadFileResponse, error) {
	return &storageV1.DownloadFileResponse{Content: &storageV1.DownloadFileResponse_File{File: []byte("example")}, SourceFileName: "test.txt", Mime: "text/plain"}, nil
}

func (*fileTransferStub) ServeImageHandler(w http.ResponseWriter, _ *http.Request) error {
	_, err := io.WriteString(w, "signed media")
	return err
}

// M0-02: both supported upload methods preserve JSON/base64 and multipart contracts.
func TestFileTransferHTTPUploadContracts(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		t.Run(method, func(t *testing.T) {
			svc := new(fileTransferStub)
			srv := kratoshttp.NewServer()
			registerFileTransferServiceHandler(srv, svc)
			req := httptest.NewRequest(method, "/api/admin/v1/file/upload", strings.NewReader(`{"file":"aGVsbG8=","sourceFileName":"test.txt","mime":"text/plain","storageObject":{"bucketName":"images","fileDirectory":"temp"}}`))
			req.Header.Set("Content-Type", "application/json")
			res := httptest.NewRecorder()
			srv.ServeHTTP(res, req)
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			require.Len(t, svc.uploads, 1)
			require.Equal(t, []byte("hello"), svc.uploads[0].GetFile())
			require.Equal(t, "temp", svc.uploads[0].GetStorageObject().GetFileDirectory())

			body := new(bytes.Buffer)
			writer := multipart.NewWriter(body)
			file, err := writer.CreateFormFile("file", "test.txt")
			require.NoError(t, err)
			_, err = io.WriteString(file, "hello")
			require.NoError(t, err)
			require.NoError(t, writer.WriteField("mime", "text/plain"))
			require.NoError(t, writer.WriteField("storageObject", `{"bucketName":"images"}`))
			require.NoError(t, writer.Close())
			req = httptest.NewRequest(method, "/api/admin/v1/file/upload", body)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			res = httptest.NewRecorder()
			srv.ServeHTTP(res, req)
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			require.Len(t, svc.uploads, 2)
			require.Equal(t, []byte("hello"), svc.uploads[1].GetFile())
			require.Equal(t, int64(5), svc.uploads[1].GetSize())
		})
	}
}

// M0-02: malformed forms and oversized bodies must never invoke storage.
func TestFileTransferHTTPRejectsInvalidUpload(t *testing.T) {
	for _, tc := range []struct{ name, contentType, body string }{
		{"bad-json", "application/json", "{"},
		{"missing-boundary", "multipart/form-data", "invalid"},
		{"missing-file", "multipart/form-data; boundary=x", "--x--\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := new(fileTransferStub)
			srv := kratoshttp.NewServer()
			registerFileTransferServiceHandler(srv, svc)
			req := httptest.NewRequest(http.MethodPost, "/api/admin/v1/file/upload", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", tc.contentType)
			res := httptest.NewRecorder()
			srv.ServeHTTP(res, req)
			require.Equal(t, http.StatusBadRequest, res.Code)
			require.Empty(t, svc.uploads)
		})
	}
	t.Run("oversized-chunked-form", func(t *testing.T) {
		svc := new(fileTransferStub)
		srv := kratoshttp.NewServer()
		registerFileTransferServiceHandler(srv, svc)
		body := io.MultiReader(strings.NewReader("--x\r\nContent-Disposition: form-data; name=\"file\"; filename=\"test.txt\"\r\n\r\n"), io.LimitReader(zeroReader{}, oss.MaxUploadSize+1), strings.NewReader("\r\n--x--\r\n"))
		req := httptest.NewRequest(http.MethodPut, "/api/admin/v1/file/upload", body)
		req.Header.Set("Content-Type", "multipart/form-data; boundary=x")
		res := httptest.NewRecorder()
		srv.ServeHTTP(res, req)
		require.Equal(t, http.StatusRequestEntityTooLarge, res.Code)
		require.Empty(t, svc.uploads)
	})
}

type zeroReader struct{}

func (zeroReader) Read(b []byte) (int, error) {
	clear(b)
	return len(b), nil
}

// M0-02: the hand-written download route keeps its existing binary/range response.
func TestFileTransferHTTPDownloadRange(t *testing.T) {
	srv := kratoshttp.NewServer()
	registerFileTransferServiceHandler(srv, new(fileTransferStub))
	req := httptest.NewRequest(http.MethodGet, "/api/admin/v1/file/download", nil)
	req.Header.Set("Range", "bytes=1-3")
	res := httptest.NewRecorder()
	srv.ServeHTTP(res, req)
	require.Equal(t, http.StatusPartialContent, res.Code)
	require.Equal(t, "xam", res.Body.String())
	require.Equal(t, "bytes 1-3/7", res.Header().Get("Content-Range"))
}

// M0-04：手写路由遵守 JSON 错误契约，旧前缀不存在 / Manual routes obey the error contract and retire the old prefix.
func TestM004FileTransferHTTPContract(t *testing.T) {
	srv := kratoshttp.NewServer(kratoshttp.ErrorEncoder(apicontract.ErrorEncoder))
	registerFileTransferServiceHandler(srv, new(fileTransferStub))
	for _, path := range []string{"/admin/v1/file/download", "/admin/v1/file/image", "/admin/v1/file/upload"} {
		response := httptest.NewRecorder()
		srv.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusNotFound, response.Code)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/admin/v1/file/download", nil)
	request.Header.Set("Range", "bytes=invalid")
	response := httptest.NewRecorder()
	srv.ServeHTTP(response, request)
	require.Equal(t, http.StatusBadRequest, response.Code)
	require.JSONEq(t, `{"code":400,"reason":"BAD_REQUEST","message":"文件范围参数无效","metadata":{}}`, response.Body.String())
}

// M0-04：签名失败的真实服务错误必须先经过审计链，再编码响应 / Actual signature failures must reach middleware before response encoding.
func TestM004SignedImageFailureReachesMiddleware(t *testing.T) {
	var observed error
	audit := func(next middleware.Handler) middleware.Handler {
		return func(ctx context.Context, request any) (any, error) {
			result, err := next(ctx, request)
			observed = err
			return result, err
		}
	}
	srv := kratoshttp.NewServer(kratoshttp.Middleware(audit), kratoshttp.ErrorEncoder(apicontract.ErrorEncoder))
	ctx := bootstrap.NewContextWithParam(context.Background(), nil, nil, bLogger.NopLogger())
	signer, err := appCrypto.NewFileURLSigner(bytes.Repeat([]byte{42}, 32)) // TEST ONLY root.
	require.NoError(t, err)
	store, err := oss.NewLocalStore(t.TempDir(), signer)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	registerFileTransferServiceHandler(srv, service.NewFileTransferService(ctx, store, nil))
	request := httptest.NewRequest(http.MethodGet, "/api/admin/v1/file/image?path=%2Fdocs%2Ffake.txt&expires=1&sig=test-only-invalid", nil)
	response := httptest.NewRecorder()
	srv.ServeHTTP(response, request)
	require.Equal(t, int32(403), kerrors.FromError(observed).Code)
	require.Equal(t, http.StatusForbidden, response.Code)
	require.JSONEq(t, `{"code":403,"reason":"FORBIDDEN","message":"文件链接无效或已过期","metadata":{}}`, response.Body.String())
}

// M0-04：有效签名后的文件错误经过审计与 JSON 编码，成功响应保留标准 HTTP 语义。 / Valid signed-file failures reach audit and JSON encoding; successful responses preserve HTTP semantics.
func TestM004SignedImageContentContract(t *testing.T) {
	require.NoError(t, appCrypto.InitGlobalEncryptor("fake-m004-server-file-signing-key", true))
	store, err := oss.NewLocalStore(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	content := []byte("fake signed file content")
	_, _, signedURL, err := store.UploadFile(context.Background(), "docs", "fixture.txt", "text/plain", content)
	require.NoError(t, err)
	for _, test := range []struct {
		name, header, value, reason string
		status                      int
		body                        []byte
	}{
		{name: "invalid-range", header: "Range", value: "bytes=invalid", status: http.StatusRequestedRangeNotSatisfiable, reason: "RANGE_NOT_SATISFIABLE"},
		{name: "range-outside-file", header: "Range", value: "bytes=1000-1001", status: http.StatusRequestedRangeNotSatisfiable, reason: "RANGE_NOT_SATISFIABLE"},
		{name: "failed-condition", header: "If-Match", value: `"test-only-missing-etag"`, status: http.StatusPreconditionFailed, reason: "PRECONDITION_FAILED"},
		{name: "full-file", status: http.StatusOK, body: content},
		{name: "partial-file", header: "Range", value: "bytes=1-3", status: http.StatusPartialContent, body: content[1:4]},
		{name: "not-modified", header: "If-Modified-Since", value: time.Now().Add(time.Hour).UTC().Format(http.TimeFormat), status: http.StatusNotModified},
	} {
		t.Run(test.name, func(t *testing.T) {
			var observed error
			response := httptest.NewRecorder()
			audit := func(next middleware.Handler) middleware.Handler {
				return func(ctx context.Context, request any) (any, error) {
					result, err := next(ctx, request)
					observed = err
					if err != nil {
						require.Empty(t, response.Body.String(), "file errors must reach middleware before writing any response")
					}
					return result, err
				}
			}
			srv := kratoshttp.NewServer(kratoshttp.Middleware(audit), kratoshttp.ErrorEncoder(apicontract.ErrorEncoder))
			ctx := bootstrap.NewContextWithParam(context.Background(), nil, nil, bLogger.NopLogger())
			registerFileTransferServiceHandler(srv, service.NewFileTransferService(ctx, store, nil))
			request := httptest.NewRequest(http.MethodGet, signedURL, nil)
			if test.header != "" {
				request.Header.Set(test.header, test.value)
			}
			srv.ServeHTTP(response, request)
			require.Equal(t, test.status, response.Code)
			if test.reason != "" {
				require.Error(t, observed)
				require.Equal(t, int32(test.status), kerrors.FromError(observed).Code)
				require.Equal(t, "application/json; charset=utf-8", response.Header().Get("Content-Type"))
				var payload map[string]any
				require.NoError(t, json.Unmarshal(response.Body.Bytes(), &payload))
				require.Equal(t, float64(test.status), payload["code"])
				require.Equal(t, test.reason, payload["reason"])
				require.NotEmpty(t, payload["message"])
				require.Equal(t, map[string]any{}, payload["metadata"])
				return
			}
			require.NoError(t, observed)
			require.Equal(t, string(test.body), response.Body.String())
			if test.status == http.StatusPartialContent {
				require.Equal(t, "bytes 1-3/24", response.Header().Get("Content-Range"))
			}
		})
	}
}

// M0-04：响应开始后的写入及关闭错误必须可审计，且不得再拼接 JSON。 / Audit write and close failures after commitment without appending JSON to file bytes.
func TestM004SignedImagePostResponseFailure(t *testing.T) {
	require.NoError(t, appCrypto.InitGlobalEncryptor("fake-m004-server-file-signing-key", true))
	store, err := oss.NewLocalStore(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	content := []byte("fake signed file content")
	_, _, signedURL, err := store.UploadFile(context.Background(), "docs", "failure.txt", "text/plain", content)
	require.NoError(t, err)
	for _, stage := range []string{"write", "close"} {
		t.Run(stage, func(t *testing.T) {
			failure := errors.New("test-only file " + stage + " failure")
			var observed error
			audit := func(next middleware.Handler) middleware.Handler {
				return func(ctx context.Context, request any) (any, error) {
					result, err := next(ctx, request)
					observed = err
					return result, err
				}
			}
			var storage oss.Store = store
			response := httptest.NewRecorder()
			var writer http.ResponseWriter = response
			var failing *fileFailureWriter
			if stage == "write" {
				failing = &fileFailureWriter{ResponseWriter: response, failure: failure}
				writer = failing
			} else {
				storage = fileCloseFailureStore{Store: store, failure: failure}
			}
			srv := kratoshttp.NewServer(kratoshttp.Middleware(audit), kratoshttp.ErrorEncoder(apicontract.ErrorEncoder))
			ctx := bootstrap.NewContextWithParam(context.Background(), nil, nil, bLogger.NopLogger())
			registerFileTransferServiceHandler(srv, service.NewFileTransferService(ctx, storage, nil))
			srv.ServeHTTP(writer, httptest.NewRequest(http.MethodGet, signedURL, nil))
			require.ErrorIs(t, observed, failure)
			require.Equal(t, http.StatusOK, response.Code)
			if stage == "write" {
				require.Equal(t, string(content[:3]), response.Body.String())
				require.Equal(t, 1, failing.calls, "the error encoder must not attempt another write")
			} else {
				require.Equal(t, string(content), response.Body.String())
			}
			require.NotContains(t, response.Header().Get("Content-Type"), "application/json")
		})
	}
}

type fileFailureWriter struct {
	http.ResponseWriter
	failure error
	calls   int
}

func (w *fileFailureWriter) Write(value []byte) (int, error) {
	w.calls++
	n, err := w.ResponseWriter.Write(value[:min(3, len(value))])
	return n, errors.Join(err, w.failure)
}

type fileCloseFailureStore struct {
	oss.Store
	failure error
}

func (s fileCloseFailureStore) VerifySignedPath(raw, expires, signature string) (string, string, error) {
	return s.Store.(interface {
		VerifySignedPath(string, string, string) (string, string, error)
	}).VerifySignedPath(raw, expires, signature)
}

func (s fileCloseFailureStore) Open(ctx context.Context, bucket, key string) (io.ReadSeekCloser, oss.ObjectInfo, error) {
	reader, info, err := s.Store.Open(ctx, bucket, key)
	if err != nil {
		return nil, info, err
	}
	return fileCloseFailureReader{ReadSeekCloser: reader, failure: s.failure}, info, nil
}

type fileCloseFailureReader struct {
	io.ReadSeekCloser
	failure error
}

func (r fileCloseFailureReader) Close() error {
	return errors.Join(r.ReadSeekCloser.Close(), r.failure)
}
