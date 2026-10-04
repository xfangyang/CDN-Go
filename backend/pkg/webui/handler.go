// Package webui 提供相互隔离的内嵌 SPA 门户。 / Package webui serves isolated embedded SPA portals.
package webui

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	kratoserrors "github.com/go-kratos/kratos/v2/errors"

	"cdn-go/pkg/apicontract"
)

// Options 明确门户边界及不可由 SPA 接管的相对路径。 / Options declare the portal boundary and excluded relative paths.
type Options struct {
	BasePath         string
	ReservedPrefixes []string
}

// Handler 只提供本门户文件和 HTML 导航回退，不列出目录。 / Handler serves portal files and HTML navigation without directory listings.
type Handler struct {
	files        fs.FS
	index        []byte
	base         string
	reserved     []string
	resourceDirs []string
}

var reservedPrefixes = []string{"/api", "/agent", "/monitor", "/license", "/events", "/healthz", "/docs", "/debug", "/q", "/swagger", "/openapi", "/__test__"}

// New 在启动时核实构建产物，避免把占位文件当作已构建门户。 / New verifies build artifacts before accepting requests.
func New(files fs.FS, options Options) (*Handler, error) {
	if files == nil || options.BasePath == "" || !strings.HasPrefix(options.BasePath, "/") || !strings.HasSuffix(options.BasePath, "/") || strings.ContainsAny(options.BasePath, "\\?#%") || path.Clean(options.BasePath)+"/" != options.BasePath && options.BasePath != "/" {
		return nil, fmt.Errorf("web UI requires a filesystem and a canonical absolute base ending in / ")
	}
	index, err := fs.ReadFile(files, "index.html")
	if err != nil {
		return nil, fmt.Errorf("web UI %s is not built; build and embed the frontend first: %w", options.BasePath, err)
	}
	if len(bytes.TrimSpace(index)) == 0 {
		return nil, fmt.Errorf("web UI %s has an empty index.html", options.BasePath)
	}
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, fmt.Errorf("read web UI resource directories: %w", err)
	}
	// Vite 按文件扩展名组织资源目录，启动时发现目录避免遗漏新的字体或图片类型。 / Discover generated directories instead of guessing font or image extensions.
	resourceDirs := []string{"assets", "css", "js", "jse", "fonts", "images", "img", "icons"}
	for _, entry := range entries {
		if entry.IsDir() {
			resourceDirs = append(resourceDirs, entry.Name())
		}
	}
	reserved := append([]string{}, reservedPrefixes...)
	for _, prefix := range options.ReservedPrefixes {
		if !strings.HasPrefix(prefix, "/") || prefix == "/" || path.Clean(prefix) != prefix {
			return nil, fmt.Errorf("invalid reserved web UI prefix %q", prefix)
		}
		reserved = append(reserved, prefix)
	}
	return &Handler{files: files, index: index, base: options.BasePath, reserved: reserved, resourceDirs: resourceDirs}, nil
}

// Accepts 在路由方法匹配前排除非门户路径，保留 API 的原始 404/405。 / Accepts excludes non-portal paths before method matching, preserving API 404/405 responses.
func (h *Handler) Accepts(r *http.Request) bool {
	if r == nil || r.URL == nil || !safePath(r) || !strings.HasPrefix(r.URL.Path, h.base) {
		return false
	}
	relative := "/" + strings.TrimPrefix(r.URL.Path, h.base)
	for _, prefix := range h.reserved {
		if hasPrefix(relative, prefix) {
			return false
		}
	}
	return true
}

func safePath(r *http.Request) bool {
	if strings.ContainsAny(r.URL.Path, "\\\x00%") || strings.Contains(r.URL.Path, "//") {
		return false
	}
	escaped := strings.ToLower(r.URL.EscapedPath())
	if strings.Contains(escaped, "%2f") || strings.Contains(escaped, "%5c") {
		return false
	}
	for _, segment := range strings.Split(r.URL.Path, "/") {
		if strings.HasPrefix(segment, ".") {
			return false
		}
	}
	return true
}

func hasPrefix(value, prefix string) bool {
	return value == prefix || strings.HasPrefix(value, prefix+"/")
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.Accepts(r) {
		notFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		apicontract.ErrorEncoder(w, r, kratoserrors.New(http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "请求方法不受支持"))
		return
	}
	name := strings.TrimPrefix(r.URL.Path, h.base)
	if name == "" || name == "index.html" {
		h.serve(w, r, "index.html", h.index)
		return
	}
	if fs.ValidPath(name) {
		data, err := fs.ReadFile(h.files, name)
		if err == nil {
			h.serve(w, r, name, data)
			return
		}
		if !errors.Is(err, fs.ErrNotExist) {
			info, statErr := fs.Stat(h.files, name)
			if statErr != nil || !info.IsDir() {
				slog.ErrorContext(r.Context(), "read embedded portal file", "error", err)
				apicontract.ErrorEncoder(w, r, kratoserrors.InternalServer("INTERNAL_SERVER_ERROR", "服务内部错误"))
				return
			}
		}
	}
	if !h.navigation(name, r.Header.Get("Accept")) {
		notFound(w, r)
		return
	}
	h.serve(w, r, "index.html", h.index)
}

func (h *Handler) navigation(name, accept string) bool {
	for _, segment := range strings.Split(name, "/") {
		if strings.Contains(segment, ".") {
			return false
		}
	}
	for _, directory := range h.resourceDirs {
		if hasPrefix(name, directory) {
			return false
		}
	}
	return acceptsHTML(accept)
}

// HTML 的显式拒绝优先于通配接受，质量值按数值而非字符串判断。 / A specific HTML rejection overrides a wildcard, with numeric quality values.
func acceptsHTML(accept string) bool {
	if accept == "" {
		return true
	}
	bestSpecificity, quality := -1, float64(0)
	for _, item := range strings.Split(accept, ",") {
		mediaType, parameters, err := mime.ParseMediaType(strings.TrimSpace(item))
		if err != nil {
			continue
		}
		specificity := -1
		switch mediaType {
		case "text/html":
			specificity = 2
		case "text/*":
			specificity = 1
		case "*/*":
			specificity = 0
		}
		if specificity < 0 {
			continue
		}
		value := float64(1)
		if raw, ok := parameters["q"]; ok {
			value, err = strconv.ParseFloat(raw, 64)
			if err != nil || math.IsNaN(value) || value < 0 || value > 1 {
				value = 0
			}
		}
		if specificity > bestSpecificity || specificity == bestSpecificity && value > quality {
			bestSpecificity, quality = specificity, value
		}
	}
	return quality > 0
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request, name string, data []byte) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if name == "index.html" {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if name != "index.html" && hashedResource.MatchString(path.Base(name)) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	contentType := resourceMIME[strings.ToLower(path.Ext(name))]
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}

func notFound(w http.ResponseWriter, r *http.Request) {
	apicontract.ErrorEncoder(w, r, kratoserrors.NotFound("NOT_FOUND", "资源不存在"))
}

// Vite 默认哈希至少八字符；未版本化文件不应用永久缓存。 / Vite's default hash has eight characters; unversioned files remain revalidatable.
var hashedResource = regexp.MustCompile(`[-.][A-Za-z0-9_-]{8,}\.[A-Za-z0-9]+$`)

// 固定 MIME 不读取宿主机的 mime.types。 / Fixed MIME types do not depend on host configuration.
var resourceMIME = map[string]string{
	".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8",
	".css": "text/css; charset=utf-8", ".json": "application/json", ".map": "application/json",
	".svg": "image/svg+xml", ".ico": "image/x-icon", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".gif": "image/gif", ".webp": "image/webp", ".avif": "image/avif",
	".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf", ".otf": "font/otf", ".eot": "application/vnd.ms-fontobject",
	".txt": "text/plain; charset=utf-8", ".wasm": "application/wasm", ".mp4": "video/mp4", ".webm": "video/webm", ".mp3": "audio/mpeg",
}
