package server

import (
	wire "cdn-go/api/gen/go/cdn/monitor/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/service"
	"cdn-go/pkg/apicontract"
	"cdn-go/pkg/monitorinstaller"
	"cdn-go/pkg/monitorproto"
	"cdn-go/pkg/routepolicy"
	"github.com/gorilla/mux"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/proto"
	"io"
	"net/http"
)

func MonitorRoutes() []routepolicy.Route {
	routes := []routepolicy.Route{}
	for _, v := range []struct {
		method, path, name string
		license            routepolicy.LicenseAction
	}{{"GET", "/monitor/install.sh", "Installer", routepolicy.LicenseRead}, {"POST", "/monitor/v1/register", "Register", routepolicy.LicenseBusiness}, {"POST", "/monitor/v1/heartbeat", "Heartbeat", routepolicy.LicenseIngest}, {"GET", "/monitor/v1/targets", "Targets", routepolicy.LicenseIngest}, {"POST", "/monitor/v1/results", "Results", routepolicy.LicenseIngest}, {"GET", "/monitor/v1/installation", "Installation", routepolicy.LicenseRead}, {"GET", "/monitor/v1/artifacts/{name}", "Artifact", routepolicy.LicenseRead}} {
		routes = append(routes, routepolicy.Route{Method: v.method, Path: v.path, Operation: "/cdn.monitor.service.v1.MonitorControlService/" + v.name, Portal: routepolicy.PortalAgent, Public: true, License: v.license})
	}
	return routes
}
func mountMonitorRoutes(router *mux.Router, s *service.MonitorControlService, insecure bool) {
	for _, route := range MonitorRoutes() {
		route := route
		router.HandleFunc(route.Path, func(w http.ResponseWriter, r *http.Request) {
			fail := func(e error) { apicontract.ErrorEncoder(w, r, e) }
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			if r.TLS == nil && !insecure {
				fail(biz.MonitorFailure("HTTPS_REQUIRED"))
				return
			}
			if r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.EscapedPath() != r.URL.Path {
				fail(biz.MonitorFailure("INVALID_REQUEST"))
				return
			}
			if route.Path == "/monitor/install.sh" {
				if r.ContentLength != 0 {
					fail(biz.MonitorFailure("INVALID_REQUEST"))
					return
				}
				w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
				if _, e := w.Write(monitorinstaller.Script); e != nil && s.Report != nil {
					s.Report(e)
				}
				return
			}
			for _, h := range []string{"Authorization", monitorproto.HeaderPointID, monitorproto.HeaderTimestamp, monitorproto.HeaderNonce, monitorproto.HeaderSignature} {
				if len(r.Header.Values(h)) > 1 {
					fail(biz.MonitorFailure("INVALID_REQUEST"))
					return
				}
			}
			if r.Header.Get("X-Node-Id") != "" {
				fail(biz.MonitorFailure("AUTHENTICATION_FAILED"))
				return
			}
			body, e := io.ReadAll(http.MaxBytesReader(w, r.Body, monitorproto.MaxBodyBytes))
			if e != nil {
				fail(biz.MonitorFailure("INVALID_REQUEST"))
				return
			}
			defer clear(body)
			if r.Method == "GET" && len(body) > 0 {
				fail(biz.MonitorFailure("INVALID_REQUEST"))
				return
			}
			token := ""
			pointID := uint64(0)
			registration := route.Path == "/monitor/v1/register"
			if registration {
				if r.Header.Get("Authorization") != "" || r.Header.Get(monitorproto.HeaderPointID) != "" || r.Header.Get(monitorproto.HeaderSignature) != "" || r.Header.Get(monitorproto.HeaderTimestamp) != "" || r.Header.Get(monitorproto.HeaderNonce) != "" {
					fail(biz.MonitorFailure("AUTHENTICATION_FAILED"))
					return
				}
			} else if (route.Path == "/monitor/v1/installation" || route.Path == "/monitor/v1/artifacts/{name}") && r.Header.Get("Authorization") != "" {
				token, e = installBearer(r.Header.Get("Authorization"))
				if e != nil || r.Header.Get(monitorproto.HeaderPointID) != "" || r.Header.Get(monitorproto.HeaderSignature) != "" || r.Header.Get(monitorproto.HeaderTimestamp) != "" || r.Header.Get(monitorproto.HeaderNonce) != "" {
					fail(biz.MonitorFailure("AUTHENTICATION_FAILED"))
					return
				}
			} else {
				if r.Header.Get("Authorization") != "" || r.Header.Get("X-Node-Id") != "" {
					fail(biz.MonitorFailure("AUTHENTICATION_FAILED"))
					return
				}
				pointID, e = monitorproto.ParseID(r.Header.Get(monitorproto.HeaderPointID))
				if e != nil {
					fail(biz.MonitorFailure("AUTHENTICATION_FAILED"))
					return
				}
				if e = s.Authenticate(r.Context(), monitorproto.Request{PointID: pointID, Method: r.Method, Path: r.URL.EscapedPath(), Timestamp: r.Header.Get(monitorproto.HeaderTimestamp), Nonce: r.Header.Get(monitorproto.HeaderNonce), Signature: r.Header.Get(monitorproto.HeaderSignature), Body: body}); e != nil {
					fail(e)
					return
				}
			}
			var response proto.Message
			switch route.Path {
			case "/monitor/v1/register":
				request := new(wire.RegisterRequest)
				if monitorproto.Decode(body, request) != nil {
					fail(biz.MonitorFailure("INVALID_REGISTER"))
					return
				}
				response, e = s.Repo.Register(r.Context(), request)
			case "/monitor/v1/heartbeat":
				request := new(wire.HeartbeatRequest)
				if monitorproto.Decode(body, request) != nil {
					fail(biz.MonitorFailure("INVALID_HEARTBEAT"))
					return
				}
				response, e = s.Repo.Heartbeat(r.Context(), pointID, request)
			case "/monitor/v1/targets":
				response, e = s.Repo.Targets(r.Context(), pointID)
			case "/monitor/v1/results":
				request := new(wire.ResultsRequest)
				if monitorproto.Decode(body, request) != nil {
					fail(biz.MonitorFailure("INVALID_RESULTS"))
					return
				}
				response, e = s.Repo.Results(r.Context(), pointID, request)
			case "/monitor/v1/installation":
				response, e = s.Repo.InstallationMetadata(r.Context(), pointID, token)
			case "/monitor/v1/artifacts/{name}":
				var raw []byte
				raw, e = s.Repo.Artifact(r.Context(), pointID, token, mux.Vars(r)["name"])
				if e == nil {
					w.Header().Set("Content-Type", "application/octet-stream")
					if _, e := w.Write(raw); e != nil && s.Report != nil {
						s.Report(e)
					}
					return
				}
			}
			if e != nil {
				fail(e)
				return
			}
			raw, e := monitorproto.Encode(response)
			if e != nil {
				fail(e)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			if _, e := w.Write(raw); e != nil && s.Report != nil {
				s.Report(e)
			}
		}).Methods(route.Method)
	}
}

// WithMonitor explicitly rebuilds only the communication handler before any listener starts.
func NewMasterHTTPServersWithMonitor(ctx *bootstrap.Context, portal http.Handler, actual []routepolicy.Endpoint, agent *service.AgentService, monitor *service.MonitorControlService) (*MasterHTTPServers, error) {
	servers, e := NewMasterHTTPServers(ctx, portal, actual, agent)
	if e != nil {
		return nil, e
	}
	comm := servers.listeners[len(servers.listeners)-1]
	handler, _, e := communicationRoutes(agent, !comm.tls, monitor)
	if e != nil {
		return nil, e
	}
	comm.server.Handler = handler
	return servers, nil
}
