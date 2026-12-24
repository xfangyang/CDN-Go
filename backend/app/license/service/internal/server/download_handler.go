package server

import (
	"context"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"

	admin "cdn-go/api/gen/go/license/admin/service/v1"
	client "cdn-go/api/gen/go/license/client/service/v1"
	"cdn-go/app/license/service/internal/auth"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/service"
	"cdn-go/pkg/apicontract"
	"cdn-go/pkg/licenseproto"
	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
)

const uploadPath = "/license/admin/v1/releases/upload"
const releaseFilePath = "/license/download/v1/releases/{id}/files/{name}"

type multipartRelease struct {
	files map[string]*multipart.FileHeader
	names []string
}

func (m multipartRelease) Names() []string                         { return m.names }
func (m multipartRelease) Open(name string) (io.ReadCloser, error) { return m.files[name].Open() }

func mountDownloads(server *kratoshttp.Server, s *service.ReleaseServices) {
	server.Route("/").POST(uploadPath, func(c kratoshttp.Context) error {
		kratoshttp.SetOperation(c, admin.OperationReleaseUploadServiceUpload)
		p, err := auth.FromContext(c)
		if err != nil {
			return err
		}
		if s == nil {
			return biz.AdminError("UNAVAILABLE")
		}
		r := c.Request()
		// Authentication and authorization are in the outer seller filter, before parsing multipart.
		if err = r.ParseMultipartForm(8 << 20); err != nil {
			return biz.AdminError("INVALID_REQUEST")
		}
		defer func() {
			if err := r.MultipartForm.RemoveAll(); err != nil && s.Report != nil {
				s.Report(err)
			}
		}()
		if len(r.MultipartForm.Value) != 1 || len(r.MultipartForm.Value["manifest"]) != 1 || len(r.MultipartForm.File) != 1 {
			return biz.AdminError("INVALID_REQUEST")
		}
		raw := []byte(r.MultipartForm.Value["manifest"][0])
		if len(raw) > licenseproto.MaxDocumentBytes {
			return biz.AdminError("INVALID_REQUEST")
		}
		files := multipartRelease{files: map[string]*multipart.FileHeader{}}
		for _, f := range r.MultipartForm.File["files"] {
			_, params, e := mime.ParseMediaType(f.Header.Get("Content-Disposition"))
			if e != nil || params["filename"] != f.Filename || !licenseproto.ValidReleaseName(f.Filename) {
				return biz.AdminError("INVALID_REQUEST")
			}
			files.names = append(files.names, f.Filename)
			files.files[f.Filename] = f
		}
		// The server request timeout also covers reading the body, so a package of real size
		// arrives with an expired context. / 全局请求超时含接收请求体的时间，保存阶段另行计时。
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c), releaseStoreTimeout)
		defer cancel()
		result, err := s.Releases.Upload(ctx, p.ID, raw, files)
		if err != nil {
			return s.Error(err)
		}
		return c.Result(http.StatusOK, result)
	})
	file := func(c kratoshttp.Context) error {
		op := client.OperationFileDownloadServiceFile
		if c.Request().Method == http.MethodHead {
			op = client.OperationFileDownloadServiceHead
		}
		kratoshttp.SetOperation(c, op)
		if s == nil {
			return biz.AdminError("UNAVAILABLE")
		}
		var path struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		if err := c.BindVars(&path); err != nil {
			return biz.AdminError("INVALID_REQUEST")
		}
		id, err := releaseID(path.ID)
		if err != nil {
			return biz.AdminError("INVALID_REQUEST")
		}
		ip, err := sourcerequest(c.Request())
		if err != nil {
			return err
		}
		reader, f, err := s.Downloads.Open(c, ip, c.Request().Header.Get("Authorization"), id, path.Name)
		if err != nil {
			return s.Error(err)
		}
		defer func() {
			if e := reader.Close(); e != nil && s.Report != nil {
				s.Report(e)
			}
		}()
		w := c.Response()
		w.Header().Set("Content-Type", "application/octet-stream")
		if f.Name == licenseproto.InstallerName {
			w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
		}
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
		w.Header().Set("ETag", `"sha256-`+f.SHA256+`"`)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, c.Request(), f.Name, time.Time{}, reader)
		return nil
	}
	server.Route("/").GET(releaseFilePath, file)
	server.Route("/").HEAD(releaseFilePath, file)
}

func sourcerequest(r *http.Request) (string, error) {
	if v, ok := r.Context().Value(downloadSourceKey{}).(string); ok && v != "" {
		return v, nil
	}
	return "", biz.AdminError("FORBIDDEN")
}

type downloadSourceKey struct{}

// TLS and URL/header boundary checks cover both generated and raw file handlers.
func downloadFilter(next http.Handler, source SourceIPPolicy) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/license/client/v1/download-token" && r.URL.Path != "/license/client/v1/releases" && !strings.HasPrefix(r.URL.Path, "/license/client/v1/releases/") && !strings.HasPrefix(r.URL.Path, "/license/download/") {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		reject := func(err error) { apicontract.ErrorEncoder(w, r, err) }
		if r.TLS == nil && !insecureClientHTTP() {
			reject(biz.ClientError("HTTPS_REQUIRED"))
			return
		}
		if r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.EscapedPath() != r.URL.Path || len(r.Header.Values("Authorization")) > 1 {
			reject(biz.AdminError("INVALID_REQUEST"))
			return
		}
		ip, err := source.Resolve(r)
		if err != nil {
			reject(biz.AdminError("INVALID_REQUEST"))
			return
		}
		ctx := service.WithDownloadContext(r.Context(), service.DownloadContext{IP: ip, Authorization: r.Header.Get("Authorization")})
		ctx = context.WithValue(ctx, downloadSourceKey{}, ip)
		r.Body = http.MaxBytesReader(w, r.Body, licenseproto.MaxDocumentBytes)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// releaseStoreTimeout bounds verifying and saving an already received release.
const releaseStoreTimeout = 10 * time.Minute

func releaseUploadLimit(s *service.ReleaseServices) int64 {
	if s == nil {
		return 1 << 20
	}
	return s.UploadLimit + (1 << 20)
}

// Keep ids in URL paths decimal and bounded by PostgreSQL bigint. / 身份不窄化到 JS number。
func releaseID(raw string) (uint64, error) {
	id, err := strconv.ParseUint(raw, 10, 63)
	if err != nil || id == 0 {
		return 0, fmt.Errorf("invalid release id")
	}
	return id, nil
}
