package server

import (
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/service"
	"cdn-go/pkg/agentproto"
	"cdn-go/pkg/apicontract"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/routepolicy"
	"encoding/base64"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"google.golang.org/protobuf/proto"
)

// AgentRoutes declares machine authentication independently of portal JWT/Casbin. / 逐条登记真实路由。
func AgentRoutes() []routepolicy.Route {
	return []routepolicy.Route{
		{Method: "GET", Path: "/agent/install.sh", Operation: nodeInstallerOperation, Public: true, Portal: routepolicy.PortalAgent, License: routepolicy.LicenseRead},
		{Method: "GET", Path: "/agent/v1/installation", Operation: pb.OperationAgentServiceInstallation, Public: true, Portal: routepolicy.PortalAgent, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/agent/v1/upgrades/{target_id}/status", Operation: pb.OperationAgentServiceUpgradeStatus, Public: true, Portal: routepolicy.PortalAgent, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/agent/v1/es-credential", Operation: pb.OperationAgentServiceESCredential, Public: true, Portal: routepolicy.PortalAgent, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/agent/v1/register", Operation: pb.OperationAgentServiceRegister, Public: true, Portal: routepolicy.PortalAgent, License: routepolicy.LicenseBusiness},
		{Method: "POST", Path: "/agent/v1/heartbeat", Operation: pb.OperationAgentServiceHeartbeat, Public: true, Portal: routepolicy.PortalAgent, License: routepolicy.LicenseIngest},
		{Method: "POST", Path: "/agent/v1/usage", Operation: pb.OperationAgentServiceUsage, Public: true, Portal: routepolicy.PortalAgent, License: routepolicy.LicenseIngest},
		{Method: "POST", Path: "/agent/v1/events", Operation: pb.OperationAgentServiceEvents, Public: true, Portal: routepolicy.PortalAgent, License: routepolicy.LicenseIngest},
		{Method: "GET", Path: "/agent/v1/configs/{version}", Operation: pb.OperationAgentServiceConfig, Public: true, Portal: routepolicy.PortalAgent, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/agent/v1/configs/{version}/result", Operation: pb.OperationAgentServiceConfigResult, Public: true, Portal: routepolicy.PortalAgent, License: routepolicy.LicenseIngest},
		{Method: "GET", Path: "/agent/v1/tasks", Operation: pb.OperationAgentServicePollTasks, Public: true, Portal: routepolicy.PortalAgent, License: routepolicy.LicenseRead},
		{Method: "POST", Path: "/agent/v1/tasks/{id}/result", Operation: pb.OperationAgentServiceTaskResult, Public: true, Portal: routepolicy.PortalAgent, License: routepolicy.LicenseIngest},
		{Method: "GET", Path: "/agent/v1/artifacts/{name}", Operation: pb.OperationAgentServiceArtifact, Public: true, Portal: routepolicy.PortalAgent, License: routepolicy.LicenseRead},
	}
}
func mountAgentRoutes(router *mux.Router, s *service.AgentService, insecure bool) {
	for _, declared := range AgentRoutes() {
		route := declared
		router.HandleFunc(route.Path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			fail := func(err error) { apicontract.ErrorEncoder(w, r, err) }
			if r.TLS == nil && !insecure {
				fail(biz.AgentError("HTTPS_REQUIRED"))
				return
			}
			if route.Path == "/agent/install.sh" {
				if r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.EscapedPath() != r.URL.Path || r.ContentLength != 0 {
					fail(biz.AgentError("INVALID_REQUEST"))
					return
				}
				w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
				if _, err := w.Write(nodeInstaller); err != nil && s != nil && s.Report != nil {
					s.Report(err)
				}
				return
			}
			if s == nil || r.URL.EscapedPath() != r.URL.Path || r.URL.ForceQuery || len(r.Header.Values("Authorization")) > 1 {
				fail(biz.AgentError("INVALID_REQUEST"))
				return
			}
			if route.Path != "/agent/v1/tasks" && r.URL.RawQuery != "" {
				fail(biz.AgentError("INVALID_REQUEST"))
				return
			}
			for _, h := range []string{agentproto.HeaderNodeID, agentproto.HeaderTimestamp, agentproto.HeaderNonce, agentproto.HeaderSignature} {
				if len(r.Header.Values(h)) > 1 {
					fail(biz.AgentError("INVALID_REQUEST"))
					return
				}
			}
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, agentproto.MaxBodyBytes))
			if err != nil {
				fail(biz.AgentError("INVALID_REQUEST"))
				return
			}
			defer clear(body)
			if r.Method == http.MethodGet && len(body) > 0 {
				fail(biz.AgentError("INVALID_REQUEST"))
				return
			}
			token := ""
			registration := route.Path == "/agent/v1/register"
			if registration {
				if r.Header.Get("Authorization") != "" || r.Header.Get(agentproto.HeaderNodeID) != "" || r.Header.Get(agentproto.HeaderSignature) != "" {
					fail(biz.AgentError("INVALID_REQUEST"))
					return
				}
			} else if (route.Path == "/agent/v1/artifacts/{name}" || route.Path == "/agent/v1/installation") && r.Header.Get("Authorization") != "" {
				token, err = installBearer(r.Header.Get("Authorization"))
				if err != nil || r.Header.Get(agentproto.HeaderNodeID) != "" || r.Header.Get(agentproto.HeaderSignature) != "" {
					fail(biz.AgentError("AUTHENTICATION_FAILED"))
					return
				}
			} else {
				if r.Header.Get("Authorization") != "" {
					fail(biz.AgentError("AUTHENTICATION_FAILED"))
					return
				}
				id, e := agentproto.ParseID(r.Header.Get(agentproto.HeaderNodeID))
				if e != nil {
					fail(biz.AgentError("AUTHENTICATION_FAILED"))
					return
				}
				ctx, e := s.Authenticate(r.Context(), agentproto.Request{NodeID: id, Method: r.Method, Path: r.URL.EscapedPath(), Body: body, Timestamp: r.Header.Get(agentproto.HeaderTimestamp), Nonce: r.Header.Get(agentproto.HeaderNonce), Signature: r.Header.Get(agentproto.HeaderSignature)})
				if e != nil {
					fail(e)
					return
				}
				r = r.WithContext(ctx)
			}
			var response proto.Message
			switch route.Path {
			case "/agent/v1/installation":
				response, err = s.InstallationMetadata(r.Context(), token)
			case "/agent/v1/upgrades/{target_id}/status":
				request := new(pb.UpgradeStatusRequest)
				id, e := agentproto.ParseID(mux.Vars(r)["target_id"])
				if e != nil || agentproto.Decode(body, request) != nil || request.TargetId != id {
					fail(biz.AgentError("INVALID_REQUEST"))
					return
				}
				response, err = s.UpgradeStatus(r.Context(), request)
			case "/agent/v1/es-credential":
				request := new(pb.ESCredentialRequest)
				if agentproto.Decode(body, request) != nil {
					fail(biz.AgentError("INVALID_REQUEST"))
					return
				}
				response, err = s.ESCredential(r.Context(), request)
			case "/agent/v1/register":
				request := new(pb.RegisterRequest)
				if agentproto.Decode(body, request) != nil {
					fail(biz.AgentError("INVALID_REQUEST"))
					return
				}
				defer clear(request.Credential)
				response, err = s.Register(r.Context(), request)
			case "/agent/v1/heartbeat":
				request := new(pb.HeartbeatRequest)
				if agentproto.Decode(body, request) != nil {
					fail(biz.AgentError("INVALID_REQUEST"))
					return
				}
				response, err = s.Heartbeat(r.Context(), request)
			case "/agent/v1/usage":
				request := new(pb.UsageRequest)
				if agentproto.Decode(body, request) != nil {
					fail(biz.AgentError("INVALID_REQUEST"))
					return
				}
				response, err = s.Usage(r.Context(), request)
			case "/agent/v1/events":
				request := new(pb.EventsRequest)
				if agentproto.Decode(body, request) != nil {
					fail(biz.AgentError("INVALID_REQUEST"))
					return
				}
				response, err = s.Events(r.Context(), request)
			case "/agent/v1/configs/{version}":
				version, e := agentproto.ParseID(mux.Vars(r)["version"])
				if e != nil {
					fail(biz.AgentError("INVALID_REQUEST"))
					return
				}
				config, e := s.DownloadConfig(r.Context(), version)
				if e != nil {
					fail(e)
					return
				}
				defer clear(config.Content)
				w.Header().Set("Content-Type", "application/gzip")
				w.Header().Set("Content-Length", strconv.FormatInt(config.Metadata.Size, 10))
				w.Header().Set(configbundle.HeaderSHA256, config.Metadata.SHA256)
				w.Header().Set(configbundle.HeaderSignature, config.Metadata.Signature)
				w.Header().Set(configbundle.HeaderSchema, strconv.FormatUint(uint64(config.Metadata.Schema), 10))
				if _, e = w.Write(config.Content); e != nil && s.Report != nil {
					s.Report(e)
				}
				return
			case "/agent/v1/configs/{version}/result":
				version, e := agentproto.ParseID(mux.Vars(r)["version"])
				request := new(pb.ConfigResultRequest)
				if e != nil || agentproto.Decode(body, request) != nil || request.Version != version {
					fail(biz.AgentError("INVALID_REQUEST"))
					return
				}
				response, err = s.ConfigResult(r.Context(), request)
			case "/agent/v1/tasks":
				request, e := pollRequest(r.URL)
				if e != nil {
					fail(e)
					return
				}
				response, err = s.PollTasks(r.Context(), request)
			case "/agent/v1/tasks/{id}/result":
				request := new(pb.TaskResultRequest)
				id, e := agentproto.ParseID(mux.Vars(r)["id"])
				if e != nil || agentproto.Decode(body, request) != nil || request.Id != id {
					fail(biz.AgentError("INVALID_REQUEST"))
					return
				}
				response, err = s.TaskResult(r.Context(), request)
			case "/agent/v1/artifacts/{name}":
				file, e := s.OpenArtifact(r.Context(), token, mux.Vars(r)["name"])
				if e != nil {
					fail(e)
					return
				}
				defer func() {
					if e := file.File.Close(); e != nil && s.Report != nil {
						s.Report(e)
					}
				}()
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Artifact.Name}))
				w.Header().Set("ETag", `"sha256-`+file.Artifact.SHA256+`"`)
				w.Header().Set("X-Release-Manifest", base64.RawURLEncoding.EncodeToString(file.Manifest))
				w.Header().Set("X-Release-Signature", file.Signature)
				http.ServeContent(w, r, file.Artifact.Name, time.Time{}, file.File)
				return
			}
			if err != nil {
				fail(err)
				return
			}
			raw, err := agentproto.Encode(response)
			if err != nil {
				fail(err)
				return
			}
			defer clear(raw)
			w.Header().Set("Content-Type", "application/json")
			if _, err = w.Write(raw); err != nil && s.Report != nil {
				s.Report(err)
			}
		}).Methods(route.Method)
	}
}
func installBearer(raw string) (string, error) {
	token, ok := strings.CutPrefix(raw, "Bearer ")
	if !ok || !agentproto.ValidToken(token) {
		return "", biz.AgentError("AUTHENTICATION_FAILED")
	}
	return token, nil
}
func pollRequest(u *url.URL) (*pb.PollTasksRequest, error) {
	values, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, biz.AgentError("INVALID_REQUEST")
	}
	req := &pb.PollTasksRequest{Wait: 25}
	for key, vs := range values {
		if len(vs) != 1 {
			return nil, biz.AgentError("INVALID_REQUEST")
		}
		v, e := strconv.ParseUint(vs[0], 10, 63)
		if e != nil || strconv.FormatUint(v, 10) != vs[0] {
			return nil, biz.AgentError("INVALID_REQUEST")
		}
		switch key {
		case "wait":
			if v > 25 {
				return nil, biz.AgentError("INVALID_REQUEST")
			}
			req.Wait = uint32(v)
		case "known_version":
			req.KnownVersion = v
		default:
			return nil, biz.AgentError("INVALID_REQUEST")
		}
	}
	return req, nil
}
