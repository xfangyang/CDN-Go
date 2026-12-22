package appconfig

// 上游 kratos 配置读取器在解析失败时会把整个文件写进日志，解码错误本身也会回显取值。
// 本文件在上游读取之前预检配置目录，并过滤运行中目录监听产生的日志。
// The upstream kratos reader logs a whole file when decoding fails, and decoder errors echo values.
// This file checks the directory before upstream reads it and filters what the running watcher logs.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/go-kratos/kratos/v2"
	"github.com/go-kratos/kratos/v2/config"
	"github.com/go-kratos/kratos/v2/config/file"
	"github.com/go-kratos/kratos/v2/encoding"
	klog "github.com/go-kratos/kratos/v2/log"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/proto"
)

// GuardInitApp 在装配后重新装上日志过滤，因为 kratos.New 会替换全局日志器。 / Reinstall the log filter after assembly because kratos.New replaces the global logger.
func GuardInitApp(initApp bootstrap.InitAppFunc) bootstrap.InitAppFunc {
	return func(ctx *bootstrap.Context) (*kratos.App, func(), error) {
		app, cleanup, err := initApp(ctx)
		guardConfigLogs()
		return app, cleanup, err
	}
}

func guardConfigLogs() {
	logger := klog.GetLogger()
	if _, guarded := logger.(configLogGuard); !guarded {
		klog.SetLogger(configLogGuard{logger})
	}
}

type configLogGuard struct{ next klog.Logger }

// 只保留上游自己拼出的文件名前缀，其余部分都可能含配置内容。 / Keep only the file name upstream formats itself; every other part may carry content.
var unsupportedConfig = regexp.MustCompile(`^Failed to config decode error: unsupported key: (.*?) format: `)

func (g configLogGuard) Log(level klog.Level, keyvals ...any) error {
	safe := slices.Clone(keyvals)
	for i, value := range safe {
		text, ok := value.(string)
		if !ok || !strings.HasPrefix(text, "Failed to config ") {
			continue
		}
		safe[i] = "failed to load a configuration file (content omitted)"
		if match := unsupportedConfig.FindStringSubmatch(text); match != nil {
			safe[i] = fmt.Sprintf("configuration file %q has an unsupported format (content omitted)", match[1])
		}
	}
	return g.next.Log(level, safe...)
}

// checkRuntimeConfig 按 kratos-bootstrap 的扫描目标预检 api/task 的配置。 / Check api/task configuration against the messages kratos-bootstrap scans.
func checkRuntimeConfig(path string, ctx *bootstrap.Context) error {
	// 路径不存在时没有可泄漏的内容，沿用上游错误。 / A missing path has nothing to leak; let upstream report it.
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		guardConfigLogs()
		return nil
	}
	targets := []proto.Message{
		new(conf.Bootstrap), new(conf.Server), new(conf.Client), new(conf.Data), new(conf.Tracer),
		new(conf.Logger), new(conf.Registry), new(conf.OSS), new(conf.Notification),
	}
	ctx.RangeCustomConfig(func(_ string, value any) bool {
		if message, ok := value.(proto.Message); ok {
			targets = append(targets, message.ProtoReflect().New().Interface())
		}
		return true
	})
	if err := scanConfig(path, targets...); err != nil {
		return err
	}
	// 上游还会单独扫描 config.yaml，被后续文件覆盖的错误值也要拦住。 / Upstream also scans config.yaml alone, including values later files override.
	remote := filepath.Join(path, "config.yaml")
	if _, err := os.Stat(remote); err == nil {
		return scanConfig(remote, targets...)
	}
	return nil
}

// scanConfig 解码配置到 targets；返回的错误只含路径或文件名。 / Decode into targets; returned errors carry only paths and file names.
func scanConfig(path string, targets ...proto.Message) error {
	guardConfigLogs()
	names, err := configFiles(path)
	if err != nil {
		return fmt.Errorf("load local configuration: %w", err)
	}
	for _, name := range names {
		if err = checkConfigSyntax(name); err != nil {
			return err
		}
	}
	if decodeConfig(path, targets...) == nil {
		return nil
	}
	for _, name := range names {
		if decodeConfig(name, targets...) != nil {
			return fmt.Errorf("configuration file %q does not match the expected structure (details omitted)", filepath.Base(name))
		}
	}
	return fmt.Errorf("configuration files in %q cannot be combined (details omitted)", path)
}

// configFiles 与上游文件源读取相同的文件：跳过子目录和隐藏文件。 / List what the upstream file source reads: no subdirectories or hidden files.
func configFiles(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{path}, nil
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
			names = append(names, filepath.Join(path, entry.Name()))
		}
	}
	return names, nil
}

var yamlErrorLine = regexp.MustCompile(`^yaml: (?:unmarshal errors:\n\s+)?line (\d+):`)

// checkConfigSyntax 拒绝无法识别或无法解析的文件，不带出解码器的原始错误。 / Reject unknown or unparsable files without exposing the decoder's error.
func checkConfigSyntax(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("load local configuration: %w", err)
	}
	name := filepath.Base(path)
	dot := strings.LastIndexByte(name, '.')
	if dot < 0 || dot == len(name)-1 {
		return nil // 无扩展名时上游按键值读取，结构错误由后续扫描发现。 / Upstream reads these as plain keys; scanning catches collisions.
	}
	codec := encoding.GetCodec(name[dot+1:])
	if codec == nil {
		return fmt.Errorf("configuration file %q has an unsupported format; move it out of the configuration directory", name)
	}
	values := map[string]any{}
	if err = codec.Unmarshal(data, &values); err != nil {
		line := ""
		if match := yamlErrorLine.FindStringSubmatch(err.Error()); match != nil {
			line = " at line " + match[1]
		}
		return fmt.Errorf("configuration file %q cannot be parsed%s (details omitted)", name, line)
	}
	return nil
}

func decodeConfig(path string, targets ...proto.Message) (err error) {
	provider := config.New(config.WithSource(file.NewSource(path)))
	defer func() { err = errors.Join(err, provider.Close()) }()
	if err = provider.Load(); err != nil {
		return err
	}
	for _, target := range targets {
		if err = provider.Scan(target); err != nil {
			return err
		}
	}
	return nil
}
