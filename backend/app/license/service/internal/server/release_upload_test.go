package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/require"

	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/auth"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/service"
	"cdn-go/pkg/licenseproto"
)

type slowUploadStore struct {
	biz.ReleaseRepository
	biz.ReleaseStorage
}

func (slowUploadStore) Stage(ctx context.Context, m licenseproto.ReleaseManifest, _ biz.ReleaseUpload) (map[string]string, func() error, error) {
	paths := map[string]string{}
	for _, f := range m.Files {
		paths[f.Name] = f.Name
	}
	return paths, func() error { return nil }, ctx.Err()
}

func (slowUploadStore) Create(ctx context.Context, _ uint64, _ licenseproto.SignedRelease, m licenseproto.ReleaseManifest, _ string, _ map[string]string) (*biz.ReleaseRecord, error) {
	return &biz.ReleaseRecord{Metadata: &pb.Release{Version: m.Version}}, ctx.Err()
}

// M9-05: a real package takes longer to arrive than the server request timeout;
// the upload must still be stored (§14.5).
func TestM905UploadOutlivesRequestTimeout(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	contents := map[string][]byte{licenseproto.InstallerName: []byte("TEST ONLY installer"), "cdn-master.tar.gz": []byte("TEST ONLY package")}
	manifest := licenseproto.ReleaseManifest{Schema: "v1", Version: "0.0.1", Channel: "trial", PublishedAt: "2026-12-24T00:00:00Z", MinimumUpgradeVersion: "0.0.0"}
	for _, name := range []string{licenseproto.InstallerName, "cdn-master.tar.gz"} {
		sum := sha256.Sum256(contents[name])
		manifest.Files = append(manifest.Files, licenseproto.ReleaseFile{Name: name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(contents[name]))})
	}
	signed, err := licenseproto.SignRelease(manifest, private)
	require.NoError(t, err)
	raw, err := json.Marshal(signed)
	require.NoError(t, err)

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	require.NoError(t, form.WriteField("manifest", string(raw)))
	for name, data := range contents {
		part, err := form.CreateFormFile("files", name)
		require.NoError(t, err)
		_, err = part.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, form.Close())

	const timeout = 100 * time.Millisecond
	store := slowUploadStore{}
	services := &service.ReleaseServices{Releases: &biz.Releases{Repo: store, Storage: store, Key: public}, UploadLimit: 1 << 20}
	app := kratoshttp.NewServer(kratoshttp.Timeout(timeout), kratoshttp.Filter(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{ID: 1})))
		})
	}))
	mountDownloads(app, services)
	target := httptest.NewServer(app)
	defer target.Close()

	reader, writer := io.Pipe()
	go func() {
		half := body.Len() / 2
		_, err := writer.Write(body.Bytes()[:half])
		if err == nil {
			time.Sleep(3 * timeout)
			_, err = writer.Write(body.Bytes()[half:])
		}
		writer.CloseWithError(err)
	}()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, target.URL+uploadPath, reader)
	require.NoError(t, err)
	request.Header.Set("Content-Type", form.FormDataContentType())
	response, err := target.Client().Do(request)
	require.NoError(t, err)
	defer func() { require.NoError(t, response.Body.Close()) }()
	answer, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, response.StatusCode, string(answer))
}
