package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	pb "cdn-go/api/gen/go/cdn/monitor/service/v1"
	"cdn-go/monitor/internal/app"
	"cdn-go/monitor/internal/config"
	"cdn-go/monitor/internal/probe"
	"cdn-go/monitor/internal/state"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var version = "development"

func run(args []string) error {
	if len(args) == 1 && (args[0] == "version" || args[0] == "--version") {
		fmt.Println(version)
		return nil
	}
	if len(args) == 1 && args[0] == "check-capability" {
		if e := probe.CheckPINGCapability(); e != nil {
			return e
		}
		fmt.Println("MONITOR_PING_CAPABILITY_OK")
		return nil
	}
	if len(args) == 0 {
		return fmt.Errorf("usage: cdn-monitor run|register|check-ping")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	configPath := flags.String("config", "", "explicit private monitor YAML")
	repair := flags.Bool("repair", false, "reuse existing identity without install token")
	ip := flags.String("ip", "", "explicit PING address")
	timeout := flags.Uint("timeout-ms", 0, "explicit PING timeout")
	if e := flags.Parse(args[1:]); e != nil {
		return e
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("MONITOR_ARGUMENT_INVALID")
	}
	if args[0] == "snapshot" {
		if *configPath == "" {
			return fmt.Errorf("MONITOR_CONFIG_REQUIRED")
		}
		c, e := config.Load(*configPath)
		if e != nil {
			return e
		}
		snapshot, e := state.ReadSnapshot(c.Root)
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(snapshot)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if args[0] == "check-ping" {
		if *ip == "" || *timeout == 0 || *timeout > 300000 {
			return fmt.Errorf("MONITOR_PING_ARGUMENT_INVALID")
		}
		if e := probe.CheckPINGCapability(); e != nil {
			return e
		}
		p, e := probe.New("")
		if e != nil {
			return e
		}
		result := p.Check(ctx, &pb.Assignment{TargetId: 1, RoundId: 1, TargetVersion: 1, PolicyVersion: 1, AssignmentVersion: 1, Ip: *ip, Protocol: "PING", TimeoutMs: uint32(*timeout), Deadline: timestamppb.New(time.Now().Add(time.Duration(*timeout) * time.Millisecond))})
		if !result.Success {
			return fmt.Errorf("MONITOR_%s", result.ErrorCode)
		}
		fmt.Println("MONITOR_PING_OK")
		return nil
	}
	if args[0] != "run" && args[0] != "register" && args[0] != "prepare" {
		return fmt.Errorf("MONITOR_COMMAND_INVALID")
	}
	if *configPath == "" {
		return fmt.Errorf("MONITOR_CONFIG_REQUIRED")
	}
	c, e := config.Load(*configPath)
	if e != nil {
		return e
	}
	token := os.Getenv("CDN_MONITOR_INSTALL_TOKEN")
	if e = os.Unsetenv("CDN_MONITOR_INSTALL_TOKEN"); e != nil {
		return e
	}
	a := &app.App{Config: c, Version: version, Token: token, Repair: *repair, RegisterOnly: args[0] == "register", PrepareOnly: args[0] == "prepare", Report: func(e error) { fmt.Fprintln(os.Stderr, e) }}
	return a.Run(ctx)
}
func main() {
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
