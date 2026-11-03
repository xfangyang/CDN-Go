package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"runtime"
	"sync"
	"time"

	pb "cdn-go/api/gen/go/cdn/monitor/service/v1"
	"cdn-go/monitor/internal/client"
	"cdn-go/monitor/internal/config"
	"cdn-go/monitor/internal/probe"
	"cdn-go/monitor/internal/state"
	"cdn-go/pkg/monitorproto"
)

type App struct {
	Config       config.Config
	Version      string
	Token        string
	Repair       bool
	RegisterOnly bool
	PrepareOnly  bool
	Report       func(error)
	// Internal fixture seams; none are configurable from the command line.
	HTTP       *http.Client
	Capability func() error
	Check      func(context.Context, *pb.Assignment) *pb.ProbeResult
}

func wait(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
func (a *App) report(e error) {
	if e != nil && a.Report != nil {
		a.Report(e)
	}
}
func (a *App) Run(ctx context.Context) (err error) {
	if e := a.Config.Validate(); e != nil {
		return e
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		if a.Capability == nil {
			return errors.New("MONITOR_LINUX_AMD64_REQUIRED")
		}
	}
	capability := a.Capability
	if capability == nil {
		capability = probe.CheckPINGCapability
	}
	if e := capability(); e != nil {
		return e
	}
	if a.Repair {
		if e := state.SafePath(a.Config.Root); e != nil {
			return e
		}
		if _, e := os.Lstat(a.Config.Root + "/state/identity.json"); e != nil {
			return errors.New("MONITOR_REPAIR_MATERIALS_MISSING")
		}
	}
	s, e := state.Open(a.Config.Root)
	if e != nil {
		return e
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	hostname, e := os.Hostname()
	if e != nil {
		return e
	}
	q, e := s.Prepare(a.Config.MasterURL, a.Config.CASHA256, a.Config.Runtime(), &pb.RegisterRequest{InstallToken: a.Token, Hostname: hostname, Os: "linux", Arch: "amd64", MonitorVersion: a.Version, Capabilities: []string{"probe.http.v1", "probe.https.v1", "probe.tcp.v1", "probe.ping.v1"}}, a.Repair)
	a.Token = ""
	if e != nil {
		return e
	}
	if a.PrepareOnly {
		if q != nil {
			clear(q.Credential)
			q.InstallToken = ""
		}
		return nil
	}
	h := a.HTTP
	if h == nil {
		h, e = client.NewHTTP(a.Config)
		if e != nil {
			return e
		}
	}
	defer h.CloseIdleConnections()
	c := &client.Client{HTTP: h, BaseURL: a.Config.MasterURL, Now: time.Now}
	if e = c.SetRuntime(s.Current.Runtime); e != nil {
		return e
	}
	if q != nil {
		defer clear(q.Credential)
		for {
			response, e := c.Register(ctx, q)
			if e == nil {
				if e = s.Registered(response); e != nil {
					return e
				}
				break
			}
			if ctx.Err() != nil {
				return nil
			}
			var failure *client.Failure
			if errors.As(e, &failure) && failure.Status < 500 && failure.Status != 429 {
				return e
			}
			a.report(e)
			if wait(ctx, time.Duration(s.Current.Runtime.PollIntervalSeconds)*time.Second) != nil {
				return nil
			}
		}
		q.InstallToken = ""
	}
	if a.RegisterOnly {
		return nil
	}
	c.PointID = s.Current.PointID
	c.Credential = append([]byte{}, s.Current.Credential...)
	defer clear(c.Credential)
	if e = c.SetRuntime(s.Current.Runtime); e != nil {
		return e
	}
	check := a.Check
	if check == nil {
		p, e := probe.New(a.Config.ProbeCAFile)
		if e != nil {
			return e
		}
		check = p.Check
	}
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	updates := make(chan *pb.RuntimeParameters, 1)
	done := make(chan struct{})
	heartbeat := func() {
		response, e := c.Heartbeat(work, &pb.HeartbeatRequest{MonitorVersion: a.Version, Capabilities: []string{"probe.http.v1", "probe.https.v1", "probe.tcp.v1", "probe.ping.v1"}})
		if e != nil {
			a.report(e)
			return
		}
		if response.ServerTime == nil || response.ServerTime.CheckValid() != nil || monitorproto.ValidateRuntime(response.Runtime) != nil {
			a.report(monitorproto.ErrInvalid)
			return
		}
		if e = c.SetRuntime(response.Runtime); e != nil {
			a.report(e)
			return
		}
		select {
		case updates <- response.Runtime:
		default:
			select {
			case <-updates:
			default:
			}
			updates <- response.Runtime
		}
	}
	heartbeat()
	go func() {
		defer close(done)
		for {
			if wait(work, time.Duration(c.Runtime().HeartbeatIntervalSeconds)*time.Second) != nil {
				return
			}
			heartbeat()
		}
	}()
	defer func() { cancel(); <-done }()
	for {
		select {
		case updated := <-updates:
			if e = s.SetRuntime(updated); e != nil {
				return e
			}
		default:
		}
		if e = a.flush(work, c, s); e != nil {
			if work.Err() != nil {
				return nil
			}
			a.report(e)
		} else if e = a.round(work, c, s, check); e != nil {
			if work.Err() != nil {
				return nil
			}
			a.report(e)
		}
		if wait(work, time.Duration(c.Runtime().PollIntervalSeconds)*time.Second) != nil {
			return nil
		}
	}
}
func (a *App) flush(ctx context.Context, c *client.Client, s *state.Store) error {
	q := s.Batch()
	if len(q.Results) == 0 {
		return nil
	}
	ack, e := c.Results(ctx, q)
	if e != nil {
		return e
	}
	return s.Acknowledge(q, ack)
}
func (a *App) round(ctx context.Context, c *client.Client, s *state.Store, check func(context.Context, *pb.Assignment) *pb.ProbeResult) error {
	started := time.Now()
	response, e := c.Targets(ctx)
	if e != nil {
		return e
	}
	if response.ServerTime == nil || response.ServerTime.CheckValid() != nil || response.ServerTime.Seconds <= 0 || len(response.Assignments) > 1024 {
		return monitorproto.ErrInvalid
	}
	if e = s.Prune(response.ServerTime.AsTime().UnixNano()); e != nil {
		return e
	}
	keys := map[string]bool{}
	assignments := []*pb.Assignment{}
	for _, assignment := range response.Assignments {
		if monitorproto.ValidateAssignment(assignment) != nil || keys[monitorproto.AssignmentKey(assignment)] {
			return monitorproto.ErrInvalid
		}
		keys[monitorproto.AssignmentKey(assignment)] = true
		if !s.Seen(assignment) && assignment.Deadline.AsTime().After(response.ServerTime.AsTime()) {
			assignments = append(assignments, assignment)
		}
	}
	type outcome struct {
		assignment *pb.Assignment
		result     *pb.ProbeResult
	}
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan outcome)
	var wg sync.WaitGroup
	workers := int(c.Runtime().Concurrency)
	queue := make(chan *pb.Assignment)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for assignment := range queue {
				deadline := started.Add(assignment.Deadline.AsTime().Sub(response.ServerTime.AsTime()))
				if !time.Now().Before(deadline) {
					continue
				}
				probeCtx, stop := context.WithDeadline(work, deadline)
				result := check(probeCtx, assignment)
				stop()
				select {
				case results <- outcome{assignment, result}:
				case <-work.Done():
					return
				}
			}
		}()
	}
	go func() {
		defer close(queue)
		for _, assignment := range assignments {
			select {
			case queue <- assignment:
			case <-work.Done():
				return
			}
		}
	}()
	go func() { wg.Wait(); close(results) }()
	var persistErr error
	for result := range results {
		if persistErr != nil {
			continue
		}
		if e = s.Spool(result.assignment, result.result); e != nil {
			persistErr = e
			cancel()
		}
	}
	if persistErr != nil {
		return persistErr
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return a.flush(ctx, c, s)
}
