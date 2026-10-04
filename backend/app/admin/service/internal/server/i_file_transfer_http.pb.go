package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	stdhttp "net/http"
	"strconv"
	"strings"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/go-kratos/kratos/v2/transport/http"
	"github.com/tx7do/go-utils/trans"

	"github.com/go-kratos/kratos/v2/encoding"
	_ "github.com/go-kratos/kratos/v2/encoding/json"

	"cdn-go/pkg/apicontract"
	"cdn-go/pkg/oss"
	kerrors "github.com/go-kratos/kratos/v2/errors"

	storageV1 "cdn-go/api/gen/go/storage/service/v1"
)

// This adapter is hand-written: multipart and binary responses are not generated.
var codec = encoding.GetCodec("json")

type fileTransferService interface {
	UploadFile(context.Context, *storageV1.UploadFileRequest) (*storageV1.UploadFileResponse, error)
	DownloadFile(context.Context, *storageV1.DownloadFileRequest) (*storageV1.DownloadFileResponse, error)
	ServeImageHandler(stdhttp.ResponseWriter, *stdhttp.Request) error
}

// Allow base64 expansion plus a bounded envelope for metadata/multipart headers.
const maxUploadRequestBytes = ((oss.MaxUploadSize + 2) / 3 * 4) + (1 << 20)

func registerFileTransferServiceHandler(srv *http.Server, svc fileTransferService) {
	r := srv.Route("/")

	r.POST("api/admin/v1/file/upload", _FileTransferService_PostUploadFile_HTTP_Handler(svc))
	r.PUT("api/admin/v1/file/upload", _FileTransferService_PutUploadFile_HTTP_Handler(svc))

	r.GET("api/admin/v1/file/download", _FileTransferService_DownloadFile_HTTP_Handler(svc))

	// R-AUTH-06：签名图片显式登记为公开 / Signed images are explicitly public in the route registry.
	// They still pass through the common middleware and verify their signature.
	r.GET("api/admin/v1/file/image", func(ctx http.Context) error {
		http.SetOperation(ctx, OperationFileTransferServiceImage)
		response := &fileResponseWriter{ResponseWriter: ctx.Response()}
		h := ctx.Middleware(func(_ context.Context, _ any) (any, error) {
			return nil, svc.ServeImageHandler(response, ctx.Request())
		})
		_, err := h(ctx, nil)
		if err != nil && response.started {
			// 审计已收到失败，开始写文件后仅记录错误，禁止追加 JSON。 / Middleware has observed the failure; never append JSON after starting a file response.
			log.Errorf("signed file response failed after headers: %v", err)
			return nil
		}
		return err
	})
}

// fileResponseWriter 记录真实响应是否已开始，不缓存文件内容。 / Track response commitment without buffering file content.
type fileResponseWriter struct {
	stdhttp.ResponseWriter
	started bool
}

func (w *fileResponseWriter) WriteHeader(code int) {
	if code >= stdhttp.StatusOK {
		w.started = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *fileResponseWriter) Write(value []byte) (int, error) {
	if !w.started {
		w.WriteHeader(stdhttp.StatusOK)
	}
	return w.ResponseWriter.Write(value)
}

const OperationFileTransferServiceImage = "/admin.service.v1.FileTransferService/Image"

const OperationFileTransferServicePostUploadFile = "/admin.service.v1.FileTransferService/PostUploadFile"
const OperationFileTransferServicePutUploadFile = "/admin.service.v1.FileTransferService/PutUploadFile"

const OperationFileTransferServiceDownloadFile = "/admin.service.v1.FileTransferService/DownloadFile"

func _FileTransferService_PostUploadFile_HTTP_Handler(svc fileTransferService) func(http.Context) error {
	return fileUploadHandler(svc, OperationFileTransferServicePostUploadFile)
}

func _FileTransferService_PutUploadFile_HTTP_Handler(svc fileTransferService) func(http.Context) error {
	return fileUploadHandler(svc, OperationFileTransferServicePutUploadFile)
}

func fileUploadHandler(svc fileTransferService, operation string) func(http.Context) error {
	return func(ctx http.Context) error {
		http.SetOperation(ctx, operation)
		request := ctx.Request()
		request.Body = stdhttp.MaxBytesReader(ctx.Response(), request.Body, maxUploadRequestBytes)
		defer func() {
			if request.MultipartForm != nil {
				if err := request.MultipartForm.RemoveAll(); err != nil {
					log.Errorf("remove temporary upload files: %v", err)
				}
			}
		}()
		h := ctx.Middleware(func(authenticated context.Context, _ any) (any, error) {
			in, err := bindUploadRequest(ctx)
			if err != nil {
				return nil, err
			}
			defer func() { in.Source = nil }()
			if err := in.Validate(); err != nil {
				return nil, apicontract.InvalidArgument("请求参数无效").WithCause(err)
			}
			return svc.UploadFile(authenticated, in)
		})
		out, err := h(ctx, nil)
		if err != nil {
			return err
		}
		return ctx.Result(200, out.(*storageV1.UploadFileResponse))
	}
}

func bindUploadRequest(ctx http.Context) (_ *storageV1.UploadFileRequest, resultErr error) {
	request := ctx.Request()
	mediaType, _, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
	if err != nil {
		return nil, storageV1.ErrorBadRequest("invalid Content-Type").WithCause(err)
	}
	in := new(storageV1.UploadFileRequest)
	if mediaType != "multipart/form-data" {
		if err := ctx.Bind(in); err != nil {
			return nil, err
		}
		return in, nil
	}
	if err := request.ParseMultipartForm(1 << 20); err != nil {
		var tooLarge *stdhttp.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, storageV1.ErrorFileTooLarge("upload request exceeds size limit")
		}
		return nil, storageV1.ErrorBadRequest("invalid multipart request").WithCause(err)
	}
	file, header, err := request.FormFile("file")
	if err != nil {
		return nil, storageV1.ErrorBadRequest("file is required").WithCause(err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			resultErr = errors.Join(resultErr, err)
		}
	}()
	content, err := io.ReadAll(io.LimitReader(file, oss.MaxUploadSize+1))
	if err != nil {
		return nil, err
	}
	if int64(len(content)) > oss.MaxUploadSize {
		return nil, storageV1.ErrorFileTooLarge("file exceeds upload size limit")
	}
	in.Source = &storageV1.UploadFileRequest_File{File: content}
	sourceFileName := request.FormValue("sourceFileName")
	if sourceFileName == "" {
		sourceFileName = header.Filename
	}
	in.SourceFileName = trans.Ptr(sourceFileName)
	contentType := request.FormValue("mime")
	if contentType == "" {
		contentType = header.Header.Get("Content-Type")
	}
	in.Mime = trans.Ptr(contentType)
	size := request.FormValue("size")
	if size == "" {
		in.Size = trans.Ptr(header.Size)
	} else {
		parsed, err := strconv.ParseInt(size, 10, 64)
		if err != nil || parsed < 0 {
			return nil, storageV1.ErrorBadRequest("invalid file size")
		}
		in.Size = trans.Ptr(parsed)
	}
	if object := request.FormValue("storageObject"); object != "" {
		in.StorageObject = new(storageV1.StorageObject)
		if err := codec.Unmarshal([]byte(object), in.StorageObject); err != nil {
			return nil, storageV1.ErrorBadRequest("invalid storage object").WithCause(err)
		}
	}
	return in, nil
}

func _FileTransferService_DownloadFile_HTTP_Handler(svc fileTransferService) func(ctx http.Context) error {
	return func(ctx http.Context) error {
		http.SetOperation(ctx, OperationFileTransferServiceDownloadFile)

		var in storageV1.DownloadFileRequest
		var err error

		if err = ctx.BindQuery(&in); err != nil {
			return err
		}

		h := ctx.Middleware(func(ctx context.Context, req interface{}) (interface{}, error) {
			aReq := req.(*storageV1.DownloadFileRequest)
			var resp *storageV1.DownloadFileResponse
			resp, err = svc.DownloadFile(ctx, aReq)
			return resp, err
		})

		// 逻辑处理，取数据
		out, err := h(ctx, &in)
		if err != nil {
			return err
		}

		reply := out.(*storageV1.DownloadFileResponse)
		rw := ctx.Response()
		if rw == nil {
			return kerrors.InternalServer("INTERNAL_SERVER_ERROR", "响应写入器不可用")
		}

		data := reply.GetFile()
		if len(data) == 0 {
			// 若没有文件字节，交由框架默认处理（保持原行为）
			return ctx.Result(200, reply)
		}

		// 基本头部
		mime := reply.GetMime()
		if mime == "" {
			mime = "application/octet-stream"
		}
		rw.Header().Set("Content-Type", mime)

		filename := reply.GetSourceFileName()
		if filename == "" {
			filename = "file"
		}

		var disposition string
		if in.GetDisposition() != "" {
			disposition = in.GetDisposition()
		} else {
			disposition = "attachment; filename=\"" + filename + "\""
		}
		rw.Header().Set("Content-Disposition", disposition)
		rw.Header().Set("Accept-Ranges", "bytes")

		// 使用 bytes.Reader 以便支持高效的部分读取/流式写入
		reader := bytes.NewReader(data)
		total := int64(len(data))

		// 检查请求是否带 Range 头（仅支持单区间，格式 bytes=start-end 或 bytes=start-）
		rangeHeader := ctx.Request().Header.Get("Range")
		if strings.HasPrefix(rangeHeader, "bytes=") {
			r := strings.TrimPrefix(rangeHeader, "bytes=")
			parts := strings.SplitN(r, "-", 2)
			if len(parts) != 2 {
				return apicontract.InvalidArgument("文件范围参数无效")
			}

			start, err1 := strconv.ParseInt(parts[0], 10, 64)
			if err1 != nil || start < 0 {
				return apicontract.InvalidArgument("文件范围参数无效")
			}

			var end int64
			if parts[1] == "" {
				end = total - 1
			} else {
				end, err1 = strconv.ParseInt(parts[1], 10, 64)
				if err1 != nil || end < start {
					return apicontract.InvalidArgument("文件范围参数无效")
				}
			}

			if start >= total {
				return kerrors.New(416, "RANGE_NOT_SATISFIABLE", "请求的文件范围不存在")
			}
			if end >= total {
				end = total - 1
			}

			length := end - start + 1
			// 设置部分响应头
			rw.Header().Set("Content-Range", "bytes "+strconv.FormatInt(start, 10)+"-"+strconv.FormatInt(end, 10)+"/"+strconv.FormatInt(total, 10))
			rw.Header().Set("Content-Length", strconv.FormatInt(length, 10))

			// 返回 206 并写入指定区间
			rw.WriteHeader(206)
			if _, err = reader.Seek(start, io.SeekStart); err != nil {
				return err
			}
			if _, err = io.CopyN(rw, reader, length); err != nil {
				return err
			}
			return nil
		}

		// 无 Range，返回完整内容（200）
		rw.Header().Set("Content-Length", strconv.FormatInt(total, 10))
		rw.WriteHeader(200)
		if _, err = io.Copy(rw, reader); err != nil {
			return err
		}
		return nil
	}
}
