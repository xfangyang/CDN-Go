package main

import (
	"cdn-go/agent/internal/app"
	"cdn-go/agent/internal/config"
	"cdn-go/agent/internal/upgrade"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
)

var version = "dev"

func run() error {
	flags := flag.NewFlagSet("cdn-agent", flag.ContinueOnError)
	path := flags.String("config", "/opt/cdn-go/agent/conf/agent.yaml", "0600 Agent configuration file")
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
	if *showVersion {
		fmt.Println(version)
		return nil
	}
	cfg, err := config.Load(*path)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	if *upgradeRecover {
		return upgrade.Recover(ctx, cfg, func(e error) { log.Printf("Agent upgrade recovery: %v", e) })
	}
	token := os.Getenv("CDN_AGENT_INSTALL_TOKEN")
	if err = os.Unsetenv("CDN_AGENT_INSTALL_TOKEN"); err != nil {
		return err
	}
	daemon := &app.App{Config: cfg, ConfigPath: *path, Version: version, Repair: *repair, Token: token, Report: func(err error) { log.Printf("Agent operation failed: %v", err) }}
	return daemon.Run(ctx)
}
func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
