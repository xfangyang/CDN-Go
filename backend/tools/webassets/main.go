// M0-08：构建并校验交付二进制的前端资源。 / Build and validate frontend resources for self-contained executables.
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	utilcrypto "github.com/tx7do/go-utils/crypto"
	"golang.org/x/net/html"
)

type portal struct{ name, service, base string }

var portals = []portal{{"admin", "admin", "/admin/"}, {"user", "admin", "/"}, {"license", "license", "/"}}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) != 1 || !filepath.IsAbs(args[0]) {
		return fmt.Errorf("usage: webassets <absolute repository directory>")
	}
	root := args[0]
	frontend := filepath.Join(root, "frontend/admin/vue-vben")
	command := exec.CommandContext(ctx, "pnpm", "--dir", frontend, "run", "build")
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	// 上游登录的公开传输编码常量必须前后端一致；它不是存储加密主密钥，且不输出到日志。 / Match the existing public login transport constant without exposing the storage encryption master key or logging the value.
	command.Env = buildEnvironment(os.Environ())
	if err := command.Run(); err != nil {
		return fmt.Errorf("build production portals: %w", err)
	}
	for _, app := range portals {
		source := filepath.Join(frontend, "apps", app.name, "dist")
		if err := validateAssets(os.DirFS(source), app.base); err != nil {
			return fmt.Errorf("validate %s portal: %w", app.name, err)
		}
		assets := filepath.Join(root, "backend/app", app.service, "service/cmd/server/assets")
		if err := copyAssets(source, assets, app.name); err != nil {
			return fmt.Errorf("embed %s portal: %w", app.name, err)
		}
		fmt.Printf("Validated and embedded %s portal at %s.\n", app.name, app.base)
	}
	return nil
}

func buildEnvironment(environ []string) []string {
	result := make([]string, 0, len(environ)+2)
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		// 构建使用仓库中的 production 配置，不继承开发服务器地址或测试桩开关。 / Use checked-in production configuration rather than inherited dev URLs or fixture flags.
		if !strings.HasPrefix(name, "VITE_") && name != "NODE_ENV" {
			result = append(result, entry)
		}
	}
	return append(result, "NODE_ENV=production", "VITE_AES_KEY="+string(utilcrypto.DefaultAESKey), "VITE_ARCHIVER=false")
}

func validateAssets(source fs.FS, base string) error {
	index, err := fs.ReadFile(source, "index.html")
	if err != nil {
		return fmt.Errorf("read production index: %w", err)
	}
	if len(index) == 0 {
		return fmt.Errorf("production index is empty")
	}
	if err = fs.WalkDir(source, ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if name == "." {
			return nil
		}
		if strings.HasPrefix(entry.Name(), ".") || entry.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("unexpected hidden file or symlink: %s", name)
		}
		if entry.IsDir() {
			return nil
		}
		switch strings.ToLower(path.Ext(name)) {
		case ".html", ".js", ".css", ".json", ".txt", ".svg", ".png", ".jpg", ".jpeg", ".gif", ".ico", ".webp", ".avif", ".woff", ".woff2", ".ttf", ".wasm":
			return nil
		default:
			return fmt.Errorf("unexpected production asset type: %s", name)
		}
	}); err != nil {
		return err
	}
	root, err := html.Parse(strings.NewReader(string(index)))
	if err != nil {
		return err
	}
	scripts := 0
	var inspect func(*html.Node) error
	inspect = func(node *html.Node) error {
		if node.Type == html.ElementNode && (node.Data == "script" || node.Data == "link") {
			for _, attr := range node.Attr {
				if attr.Key != "src" && attr.Key != "href" {
					continue
				}
				reference, parseErr := url.Parse(attr.Val)
				if parseErr != nil || reference.IsAbs() || reference.Host != "" || reference.Fragment != "" || !strings.HasPrefix(reference.Path, base) {
					return fmt.Errorf("asset reference is outside portal base %s", base)
				}
				name := strings.TrimPrefix(reference.Path, base)
				if !fs.ValidPath(name) || strings.ContainsRune(name, '\\') {
					return fmt.Errorf("invalid production asset reference")
				}
				info, statErr := fs.Stat(source, name)
				if statErr != nil || !info.Mode().IsRegular() || info.Size() == 0 {
					return fmt.Errorf("missing or empty referenced production asset: %s", name)
				}
				if node.Data == "script" {
					scripts++
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if err := inspect(child); err != nil {
				return err
			}
		}
		return nil
	}
	if err = inspect(root); err != nil {
		return err
	}
	if scripts == 0 {
		return fmt.Errorf("production index has no executable asset")
	}
	return nil
}

func copyAssets(source, assets, app string) (resultErr error) {
	stage, err := os.MkdirTemp(assets, ".web-build-")
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, os.RemoveAll(stage)) }()
	if err = os.CopyFS(stage, os.DirFS(source)); err != nil {
		return err
	}
	destination := filepath.Join(assets, "web", app)
	if err = os.MkdirAll(filepath.Dir(destination), 0755); err != nil {
		return err
	}
	// 只替换当前应用的生成目录，保留其它门户及受版本控制的嵌入说明。 / Replace only this application's generated directory, preserving other portals and tracked embedding documentation.
	if err = os.RemoveAll(destination); err != nil {
		return err
	}
	return os.Rename(stage, destination)
}
