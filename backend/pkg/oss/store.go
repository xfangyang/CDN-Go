package oss

import (
	"context"
	"io"
	"time"
)

const (
	DefaultRootDir     = "/opt/cdn-go/data/files"
	DefaultContentType = "application/octet-stream"
	DefaultDownloadTTL = time.Hour
	MediaURLTTL        = 365 * 24 * time.Hour
)

// ObjectInfo 描述文件本身，不泄露底层存储实现类型。
type ObjectInfo struct {
	Bucket, Key, ContentType, Checksum string
	Size                               int64
	ModifiedAt                         time.Time
}

// Store 为上传、头像及下载提供统一文件存储。
type Store interface {
	UploadFile(context.Context, string, string, string, []byte) (ObjectInfo, string, string, error)
	Open(context.Context, string, string) (io.ReadSeekCloser, ObjectInfo, error)
	DeleteFile(context.Context, string, string) error
	SignedURL(context.Context, string, string, time.Duration) (string, error)
}
