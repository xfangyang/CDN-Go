package main

import (
	"cdn-go/agent/internal/app"
	"cdn-go/agent/internal/apply"
	"cdn-go/agent/internal/config"
	"cdn-go/agent/internal/filebeat"
	"cdn-go/agent/internal/ownership"
	"cdn-go/agent/internal/spool"
	"cdn-go/agent/internal/state"
	"cdn-go/agent/internal/upgrade"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

var version = "dev"

func run() error {
	flags := flag.NewFlagSet("cdn-agent", flag.ContinueOnError)
	path := flags.String("config", "/opt/cdn-go/agent/conf/agent.yaml", "0600 Agent configuration file")
	purgeCheck := flags.Bool("purge-check", false, "read-only check of retained accounting before authorized local purge")
	reopen := flags.Bool("reopen-logs", false, "reopen owned logs after daily rotation")
	edgeStart := flags.Bool("edge-start", false, "start the owned OpenResty master for systemd")
	edgeStop := flags.Bool("edge-stop", false, "stop the owned OpenResty master for systemd")
	prepareOnly := flags.Bool("prepare-only", false, "persist initial identity without network access")
	registerOnly := flags.Bool("register-only", false, "complete exact registration and exit")
	repair := flags.Bool("repair", false, "reuse the existing identity without an install token")
	showVersion := flags.Bool("version", false, "print version")
	upgradeRecover := flags.Bool("upgrade-recover", false, "resume an existing Agent upgrade in its independent recovery service")
	if err := flags.Parse(os.Args[1:]); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments")
	}
	operations := 0
	for _, enabled := range []bool{*edgeStart, *edgeStop, *prepareOnly, *registerOnly, *upgradeRecover, *reopen, *purgeCheck} {
		if enabled {
			operations++
		}
	}
	if operations > 1 {
		return fmt.Errorf("conflicting Agent operations")
	}
	if *showVersion {
		fmt.Println(version)
		return nil
	}
	cfg, err := config.Load(*path)
	if err != nil {
		return err
	}
	if cfg.ManagedServices {
		if err = os.Setenv(ownership.Environment, filepath.Join(cfg.Root, "install/ownership.json")); err != nil {
			return err
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	if *purgeCheck {
		identity, e := (&state.Store{Root: cfg.Root}).Load()
		if e != nil {
			return e
		}
		var node uint64
		var installation string
		if identity != nil {
			node = identity.NodeID
			installation = identity.InstallationID
		}
		return spool.CheckPurge(filepath.Join(cfg.Root, "usage-spool"), node, installation, time.Now())
	}
	if *reopen {
		if err = filebeat.PrepareRotation(cfg.FilebeatRoot); err != nil {
			return err
		}
		return (apply.OpenResty{Binary: cfg.OpenRestyBinary, EdgeRoot: cfg.EdgeDirectory()}).Reopen(ctx)
	}
	if *edgeStart || *edgeStop {
		runtime := apply.OpenResty{Binary: cfg.OpenRestyBinary, EdgeRoot: cfg.EdgeDirectory()}
		if *edgeStart && *edgeStop {
			return fmt.Errorf("conflicting edge operations")
		}
		if *edgeStart {
			return runtime.Reload(ctx)
		}
		return runtime.Stop(ctx)
	}
	if *upgradeRecover {
		return upgrade.Recover(ctx, cfg, func(e error) { log.Printf("Agent upgrade recovery: %v", e) })
	}
	token := os.Getenv("CDN_AGENT_INSTALL_TOKEN")
	if err = os.Unsetenv("CDN_AGENT_INSTALL_TOKEN"); err != nil {
		return err
	}
	daemon := &app.App{Config: cfg, ConfigPath: *path, Version: version, Repair: *repair, PrepareOnly: *prepareOnly, RegisterOnly: *registerOnly, Token: token, Report: func(err error) { log.Printf("Agent operation failed: %v", err) }}
	return daemon.Run(ctx)
}
func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
