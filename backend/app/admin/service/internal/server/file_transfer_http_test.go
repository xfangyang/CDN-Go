package server

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/proto"

	storageV1 "cdn-go/api/gen/go/storage/service/v1"
	"cdn-go/pkg/oss"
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
			req := httptest.NewRequest(method, "/admin/v1/file/upload", strings.NewReader(`{"file":"aGVsbG8=","sourceFileName":"test.txt","mime":"text/plain","storageObject":{"bucketName":"images","fileDirectory":"temp"}}`))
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
			req = httptest.NewRequest(method, "/admin/v1/file/upload", body)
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
			req := httptest.NewRequest(http.MethodPost, "/admin/v1/file/upload", strings.NewReader(tc.body))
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
		req := httptest.NewRequest(http.MethodPut, "/admin/v1/file/upload", body)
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
	req := httptest.NewRequest(http.MethodGet, "/admin/v1/file/download", nil)
	req.Header.Set("Range", "bytes=1-3")
	res := httptest.NewRecorder()
	srv.ServeHTTP(res, req)
	require.Equal(t, http.StatusPartialContent, res.Code)
	require.Equal(t, "xam", res.Body.String())
	require.Equal(t, "bytes 1-3/7", res.Header().Get("Content-Range"))
}
