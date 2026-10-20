package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/appconfig"
	"github.com/redis/go-redis/v9"
	"github.com/spf13/cobra"
)

func registerKeyCommands(root *cobra.Command) {
	root.AddCommand(newKeysCommand(runKeyCommand))
}

func newKeysCommand(run func(context.Context, string, string, int, int) (biz.RotationProgress, error)) *cobra.Command {
	keys := &cobra.Command{Use: "keys", Short: "Inspect and resume data re-encryption; never exports or deletes keys", Args: cobra.NoArgs,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			daemon, err := cmd.Flags().GetBool("daemon")
			if err != nil {
				return err
			}
			if daemon {
				return fmt.Errorf("keys cannot run as a daemon")
			}
			return nil
		},
		RunE: func(*cobra.Command, []string) error { return fmt.Errorf("select keys status or keys reencrypt") },
	}
	for _, action := range []string{"status", "reencrypt"} {
		batchSize, maxBatches := 100, 0
		command := &cobra.Command{Use: action, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
			if batchSize < 1 || batchSize > 1000 || maxBatches < 0 {
				return fmt.Errorf("batch-size must be 1-1000 and max-batches must be nonnegative")
			}
			path, err := cmd.Flags().GetString("conf")
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			p, err := run(ctx, path, action, batchSize, maxBatches)
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(p)
		}}
		if action == "reencrypt" {
			command.Flags().IntVar(&batchSize, "batch-size", 100, "Rows per committed batch (1-1000)")
			command.Flags().IntVar(&maxBatches, "max-batches", 0, "Stop after this many batches; 0 continues until verified")
		}
		keys.AddCommand(command)
	}
	return keys
}

func runKeyCommand(ctx context.Context, path, action string, batchSize, maxBatches int) (p biz.RotationProgress, err error) {
	cfg, err := appconfig.Load(path, "CDN_MASTER")
	if err != nil {
		return p, err
	}
	keys, err := appconfig.MasterKeyring()
	if err != nil {
		return p, err
	}
	driver, err := appconfig.OpenDatabase(ctx, cfg.GetData().GetDatabase())
	if err != nil {
		return p, err
	}
	client := ent.NewClient(ent.Driver(driver))
	defer func() { err = errors.Join(err, client.Close()) }()
	runner, err := appconfig.MigrationRunner("CDN_MASTER", migrations.Files)
	if err != nil {
		return p, err
	}
	if err = runner.Check(ctx, driver.DB()); err != nil {
		return p, err
	}
	cacheConfig := cfg.GetData().GetRedis()
	cache := redis.NewClient(&redis.Options{Addr: cacheConfig.GetAddr(), Password: cacheConfig.GetPassword(), DB: int(cacheConfig.GetDb())})
	defer func() { err = errors.Join(err, cache.Close()) }()
	repo := data.NewSecretRotationRepo(client, cache, "postgres")
	if action == "status" {
		return repo.Status(ctx)
	}
	return (biz.SecretRotationUsecase{Repository: repo, Keys: keys}).Reencrypt(ctx, batchSize, maxBatches)
}
