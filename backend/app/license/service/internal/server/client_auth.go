package server

import (
	"bytes"
	"io"
	"net/http"
	"strings"

	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/service"
	"cdn-go/pkg/apicontract"
	"cdn-go/pkg/licenseproto"
	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
	"google.golang.org/protobuf/encoding/protojson"
)

type ClientOptions struct {
	Seller   *service.SellerServices
	Store    *service.StoreServices
	Releases *service.ReleaseServices
	Service  *service.ClientService
	Source   SourceIPPolicy
}

const activatePath = "/license/client/v1/activate"
const checkPath = "/license/client/v1/check"

func clientFilter(next http.Handler, options ClientOptions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || (r.URL.Path != activatePath && r.URL.Path != checkPath) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		reject := func(err error) { apicontract.ErrorEncoder(w, r, err) }
		if r.TLS == nil && !insecureClientHTTP() {
			reject(biz.ClientError("HTTPS_REQUIRED"))
			return
		}
		if r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.EscapedPath() != r.URL.Path {
			reject(biz.ClientError("INVALID_REQUEST"))
			return
		}
		source, err := options.Source.Resolve(r)
		if err != nil {
			reject(biz.ClientError("INVALID_REQUEST"))
			return
		}
		authenticated := service.ClientContext{SourceIP: source}
		if r.URL.Path == checkPath {
			for _, name := range []string{licenseproto.HeaderDeployment, licenseproto.HeaderTimestamp, licenseproto.HeaderNonce, licenseproto.HeaderSignature} {
				if len(r.Header.Values(name)) != 1 || strings.TrimSpace(r.Header.Get(name)) == "" {
					reject(biz.ClientError("BINDING_NOT_FOUND"))
					return
				}
			}
		}
		r.Body = http.MaxBytesReader(w, r.Body, licenseproto.MaxDocumentBytes)
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			reject(biz.ClientError("INVALID_REQUEST"))
			return
		}
		if r.URL.Path == checkPath {
			authenticated.Authentication, err = options.Service.Authenticate(r.Context(), licenseproto.RequestSignature{Method: r.Method, Path: r.URL.EscapedPath(), Body: raw, Deployment: r.Header.Get(licenseproto.HeaderDeployment), Timestamp: r.Header.Get(licenseproto.HeaderTimestamp), Nonce: r.Header.Get(licenseproto.HeaderNonce), Signature: r.Header.Get(licenseproto.HeaderSignature)})
			if err != nil {
				reject(err)
				return
			}
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		next.ServeHTTP(w, r.WithContext(service.WithClientContext(r.Context(), authenticated)))
	})
}

// Emit empty features and zero grace_days: every signed v1 field is required. / 必须输出签名载荷的空数组和零值。
func clientResponseEncoder(w http.ResponseWriter, r *http.Request, value any) error {
	if response, ok := value.(*pb.GrantResponse); ok {
		raw, err := (protojson.MarshalOptions{EmitUnpopulated: true}).Marshal(response)
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "application/json")
		_, err = w.Write(raw)
		return err
	}
	return kratoshttp.DefaultResponseEncoder(w, r, value)
}
