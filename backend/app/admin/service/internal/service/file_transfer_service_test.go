package service

import (
	"bytes"
	"context"
	"encoding/base64"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"

	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	storageV1 "cdn-go/api/gen/go/storage/service/v1"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/ent/file"
	"cdn-go/app/admin/service/internal/data/enttest"
	appCrypto "cdn-go/pkg/crypto"
	"cdn-go/pkg/middleware/auth"
	"cdn-go/pkg/oss"
)

func newServiceLocalStore(t *testing.T) *oss.LocalStore {
	t.Helper()
	require.NoError(t, appCrypto.InitGlobalEncryptor("fake-service-file-signing-key", true))
	store, err := oss.NewLocalStore(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	return store
}

// M0-02: 上传保持现有契约，LOCAL 元数据可用于下载与删除。
func TestFileTransferService_LocalUploadDownloadDelete(t *testing.T) {
	store := newServiceLocalStore(t)
	client := enttest.NewEntClientForTest(t)
	ctx := auth.NewContext(enttest.NewSystemViewerCtx(context.Background()), &authenticationV1.UserTokenPayload{UserId: 42})
	bootstrapCtx := bootstrap.NewContextWithParam(ctx, nil, nil, bLogger.NopLogger())
	repo := data.NewFileRepo(bootstrapCtx, client)
	svc := NewFileTransferService(bootstrapCtx, store, repo)
	content := []byte("fake file content for local storage")
	upload, err := svc.UploadFile(ctx, &storageV1.UploadFileRequest{
		Source: &storageV1.UploadFileRequest_File{File: content}, Mime: trans.Ptr("text/plain"),
		SourceFileName: trans.Ptr("fixture.txt"), StorageObject: &storageV1.StorageObject{
			BucketName: trans.Ptr("docs"), ObjectName: trans.Ptr("nested/no-extension"),
		},
	})
	require.NoError(t, err)
	require.NotEmpty(t, upload.GetPublicUrl())
	require.Equal(t, upload.GetObjectName(), upload.GetPublicUrl())
	row, err := client.Client().File.Query().Only(ctx)
	require.NoError(t, err)
	require.Equal(t, file.ProviderLocal, *row.Provider)
	require.Equal(t, "no-extension", *row.SaveFileName)
	download, err := svc.DownloadFile(ctx, &storageV1.DownloadFileRequest{Selector: &storageV1.DownloadFileRequest_FileId{FileId: row.ID}})
	require.NoError(t, err)
	require.Equal(t, content, download.GetFile())
	download, err = svc.DownloadFile(ctx, &storageV1.DownloadFileRequest{
		Selector: &storageV1.DownloadFileRequest_FileId{FileId: row.ID}, PreferPresignedUrl: trans.Ptr(true),
	})
	require.NoError(t, err)
	response := httptest.NewRecorder()
	require.NoError(t, svc.ServeImageHandler(response, httptest.NewRequest(http.MethodGet, download.GetDownloadUrl(), nil)))
	require.Equal(t, http.StatusOK, response.Code)
	require.Equal(t, content, response.Body.Bytes())
	download, err = svc.DownloadFile(ctx, &storageV1.DownloadFileRequest{
		Selector: &storageV1.DownloadFileRequest_FileId{FileId: row.ID}, RangeStart: trans.Ptr(int64(5)), RangeEnd: trans.Ptr(int64(8)),
	})
	require.NoError(t, err)
	require.Equal(t, content[5:9], download.GetFile())
	_, err = NewFileService(bootstrapCtx, repo, store).Delete(ctx, &storageV1.DeleteFileRequest{QueryBy: &storageV1.DeleteFileRequest_Id{Id: row.ID}})
	require.NoError(t, err)
	_, _, err = store.Open(ctx, "docs", "nested/no-extension")
	require.Error(t, err)
	count, err := client.Client().File.Query().Count(ctx)
	require.NoError(t, err)
	require.Zero(t, count)
}

// M0-02: 媒体接口无需登录，但必须拒绝过期、篡改与越界凭证。
func TestFileTransferService_LocalMediaRejectsInvalidAccess(t *testing.T) {
	store := newServiceLocalStore(t)
	svc := &FileTransferService{mc: store}
	_, _, address, err := store.UploadFile(context.Background(), "docs", "fixture.txt", "text/plain", []byte("fake media fixture"))
	require.NoError(t, err)
	u, err := url.Parse(address)
	require.NoError(t, err)
	for _, test := range []struct {
		name, path string
		expiry     int64
		tamper     bool
	}{
		{"tampered", u.Query().Get("path"), time.Now().Add(time.Hour).Unix(), true},
		{"expired", u.Query().Get("path"), time.Now().Add(-time.Second).Unix(), false},
		{"traversal", "/docs/../fixture.txt", time.Now().Add(time.Hour).Unix(), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			expires := strconv.FormatInt(test.expiry, 10)
			sig, err := appCrypto.SignData(test.path + "|" + expires)
			require.NoError(t, err)
			if test.tamper {
				sig = "fake-tampered-signature"
			}
			query := url.Values{"path": {test.path}, "expires": {expires}, "sig": {sig}}
			response := httptest.NewRecorder()
			err = svc.ServeImageHandler(response, httptest.NewRequest(http.MethodGet, "/api/admin/v1/file/image?"+query.Encode(), nil))
			require.Equal(t, int32(http.StatusForbidden), kerrors.FromError(err).Code)
			require.Empty(t, response.Body.String(), "M0-04: the error must reach audit middleware before HTTP encoding")
		})
	}
	_, err = svc.UploadFile(context.Background(), &storageV1.UploadFileRequest{Source: &storageV1.UploadFileRequest_Presign{Presign: &storageV1.PresignOption{}}})
	require.Error(t, err, "直传继续禁用")
	_, err = svc.downloadFileFromURL(context.Background(), "http://127.0.0.1/private-fixture")
	require.Error(t, err, "URL 下载继续拒绝本地地址")
}

// M0-02: 头像 base64 上传使用本地存储，返回可直接预览的签名地址。
func TestUserProfileService_UploadAvatarLocalStore(t *testing.T) {
	store := newServiceLocalStore(t)
	stub := &userProfileUserRepoStub{}
	svc := &UserProfileService{mc: store, userRepo: stub, log: bLogger.NewHelper(bLogger.NopLogger())}
	var pngData bytes.Buffer
	require.NoError(t, png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 1, 1))))
	ctx := auth.NewContext(context.Background(), &authenticationV1.UserTokenPayload{UserId: 42})
	response, err := svc.UploadAvatar(ctx, &identityV1.UploadAvatarRequest{Source: &identityV1.UploadAvatarRequest_ImageBase64{ImageBase64: base64.StdEncoding.EncodeToString(pngData.Bytes())}})
	require.NoError(t, err)
	require.Len(t, stub.capturedUpdates, 1)
	require.Equal(t, uint32(42), stub.capturedUpdates[0].GetId(), "M0-02: 头像更新必须满足真实仓储的顶层 ID 契约")
	require.Equal(t, uint32(42), stub.capturedUpdates[0].Data.GetId())
	require.Equal(t, response.GetUrl(), stub.capturedUpdates[0].Data.GetAvatar())
	media := httptest.NewRecorder()
	require.NoError(t, (&FileTransferService{mc: store}).ServeImageHandler(media, httptest.NewRequest(http.MethodGet, response.GetUrl(), nil)))
	require.Equal(t, http.StatusOK, media.Code)
	require.Equal(t, pngData.Bytes(), media.Body.Bytes())
}
