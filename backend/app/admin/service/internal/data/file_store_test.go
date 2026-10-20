package data

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-kratos/kratos/v2/config"
	configFile "github.com/go-kratos/kratos/v2/config/file"
	_ "github.com/go-kratos/kratos/v2/encoding/yaml"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"

	cdnConf "cdn-go/api/gen/go/cdn/conf/v1"
)

// M0-02: 自定义配置扫描完整 YAML，storage.root_dir 必须真正控制文件目录。
func TestNewFileStore_CustomConfiguration(t *testing.T) {
	dir := t.TempDir()
	signing := filepath.Join(dir, "test-only-signing-root.key")
	require.NoError(t, os.WriteFile(signing, bytes.Repeat([]byte{42}, 32), 0600)) // TEST ONLY signing root.
	t.Setenv("CDN_MASTER_FILE_SIGNING_KEY_FILE", signing)
	root := filepath.Join(dir, "configured-files")
	configPath := filepath.Join(dir, "storage.yaml")
	require.NoError(t, os.WriteFile(configPath, []byte(fmt.Sprintf("storage:\n  root_dir: %s\n", root)), 0o600))
	loader := config.New(config.WithSource(configFile.NewSource(configPath)))
	require.NoError(t, loader.Load())
	t.Cleanup(func() { require.NoError(t, loader.Close()) })
	cfg := &cdnConf.StorageConfig{}
	require.NoError(t, loader.Scan(cfg))
	require.Equal(t, root, cfg.GetStorage().GetRootDir())
	ctx := bootstrap.NewContextWithParam(context.Background(), nil, nil, bLogger.NopLogger())
	ctx.SetCustomConfig("storage", cfg)
	store, cleanup, err := NewFileStore(ctx)
	require.NoError(t, err)
	require.NotNil(t, store)
	t.Cleanup(cleanup)
	st, err := os.Stat(root)
	require.NoError(t, err)
	require.True(t, st.IsDir())
}
