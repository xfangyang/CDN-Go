package webui

import (
	"io/fs"
	"mime"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"
)

func testFiles() fstest.MapFS {
	return fstest.MapFS{
		"index.html":       {Data: []byte("<!doctype html><title>test portal</title>")},
		"assets/app.js":    {Data: []byte("export const portal = true;")},
		"assets/app.css":   {Data: []byte("body{color:red}")},
		"assets/logo.svg":  {Data: []byte("<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>")},
		"assets/font.woff": {Data: []byte("fake-font-for-test")},
	}
}

// M0-08：深链仅回退到本门户，资源、保留前缀和非法路径不回退。 / Deep links stay inside their portal, excluding assets, reserved prefixes and invalid paths.
func TestM008PortalFallbackBoundaries(t *testing.T) {
	handler, err := New(testFiles(), Options{BasePath: "/admin/", ReservedPrefixes: []string{"/v1", "/user"}})
	require.NoError(t, err)
	for _, test := range []struct {
		path, accept string
		status       int
	}{
		{"/admin/", "", 200}, {"/admin/auth/login", "text/html", 200}, {"/admin/nested/page/", "text/html", 200},
		{"/admin/unknown", "application/json", 404}, {"/admin/unknown", "text/html;q=0", 404},
		{"/admin/assets/missing.js", "text/html", 404}, {"/admin/assets/missing", "text/html", 404}, {"/admin/assets/", "text/html", 404},
		{"/admin/assets", "text/html", 404}, {"/admin/images/missing", "text/html", 404}, {"/admin/missing.js", "text/html", 404},
		{"/admin/api/missing", "text/html", 404}, {"/admin/v1/users", "text/html", 404}, {"/admin/user/about", "text/html", 404},
		{"/admin/docs", "text/html", 404}, {"/admin/debug/pprof/", "text/html", 404}, {"/admin/healthz/subpath", "text/html", 404},
		{"/admin/license/client/v1/activate", "text/html", 404}, {"/admin/__test__/portal-state", "text/html", 404},
		{"/admin/../about", "text/html", 404}, {"/admin/%2e%2e/about", "text/html", 404}, {"/admin/%2fabout", "text/html", 404},
		{"/admin/%5cabout", "text/html", 404}, {"/admin/%252fabout", "text/html", 404}, {"/admin//about", "text/html", 404},
		{"/admin/.env", "text/html", 404}, {"/administrator/about", "text/html", 404}, {"/about", "text/html", 404},
	} {
		t.Run(test.path+test.accept, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, test.path, nil)
			request.Header.Set("Accept", test.accept)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			require.Equal(t, test.status, response.Code)
			if test.status == http.StatusOK {
				require.Contains(t, response.Header().Get("Content-Type"), "text/html")
				require.Contains(t, response.Body.String(), "test portal")
			} else {
				require.Contains(t, response.Header().Get("Content-Type"), "application/json")
				require.Contains(t, response.Body.String(), `"code":404`)
				require.NotContains(t, response.Body.String(), "test portal")
			}
		})
	}
}

// M0-08：静态资源 MIME、HEAD 和范围请求保持 HTTP 语义。 / Static files preserve MIME, HEAD and byte-range semantics.
func TestM008StaticHTTP(t *testing.T) {
	handler, err := New(testFiles(), Options{BasePath: "/"})
	require.NoError(t, err)
	for _, test := range []struct{ path, mime string }{{"/", "text/html"}, {"/assets/app.js", "javascript"}, {"/assets/app.css", "text/css"}, {"/assets/logo.svg", "image/svg+xml"}, {"/assets/font.woff", "font/woff"}} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(method, test.path, nil))
			require.Equal(t, http.StatusOK, response.Code)
			require.Contains(t, response.Header().Get("Content-Type"), test.mime)
			require.Equal(t, "nosniff", response.Header().Get("X-Content-Type-Options"))
			require.NotEmpty(t, response.Header().Get("Content-Length"))
			if method == http.MethodHead {
				require.Empty(t, response.Body.String())
			}
		}
	}
	request := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	request.Header.Set("Range", "bytes=0-5")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	require.Equal(t, http.StatusPartialContent, response.Code)
	require.Equal(t, "export", response.Body.String())
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/", nil))
	require.Equal(t, http.StatusMethodNotAllowed, response.Code)
	require.Equal(t, "GET, HEAD", response.Header().Get("Allow"))
}

// M0-08：未准备的构建产物必须明确失败，不能提供虚假的成功页面。 / Missing build output must fail explicitly instead of serving a fake success page.
func TestM008MissingBuildFails(t *testing.T) {
	for _, files := range []fs.FS{nil, fstest.MapFS{"README.md": {Data: []byte("placeholder")}}, fstest.MapFS{"index.html": {Data: []byte(" ")}}} {
		_, err := New(files, Options{BasePath: "/"})
		require.Error(t, err)
	}
	for _, base := range []string{"", "admin/", "/admin", "/admin/../", "/admin//", "/admin%2f/"} {
		_, err := New(testFiles(), Options{BasePath: base})
		require.Error(t, err)
	}
}

// M0-08：从构建文件发现资源目录，未知扩展名目录中的缺失资源也不能回退为页面。 / Discover asset directories so new extension folders never fall back to HTML.
func TestM008GeneratedResourceDirectories(t *testing.T) {
	files := testFiles()
	files["ttf/font.ttf"] = &fstest.MapFile{Data: []byte("\x00\x01\x00\x00test-only-font")}
	files["new-format/image.bin"] = &fstest.MapFile{Data: []byte("test-only-image")}
	for _, base := range []string{"/", "/admin/"} {
		handler, err := New(files, Options{BasePath: base})
		require.NoError(t, err)
		for _, name := range []string{"ttf", "ttf/", "ttf/missing", "ttf/missing.ttf", "new-format", "new-format/", "new-format/nested/missing"} {
			response := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, base+name, nil)
			request.Header.Set("Accept", "text/html")
			handler.ServeHTTP(response, request)
			require.Equal(t, http.StatusNotFound, response.Code, base+name)
			require.Contains(t, response.Header().Get("Content-Type"), "application/json")
		}
		for _, name := range []string{"ttf/font.ttf", "new-format/image.bin", "about/details"} {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, base+name, nil))
			require.Equal(t, http.StatusOK, response.Code, base+name)
		}
	}
}

// M0-08：回退遵守 Accept 质量值和媒体类型特异度，不能越过显式拒绝。 / SPA fallback respects quality values and media specificity without bypassing explicit rejection.
func TestM008NavigationAcceptNegotiation(t *testing.T) {
	handler, err := New(testFiles(), Options{BasePath: "/"})
	require.NoError(t, err)
	for _, test := range []struct {
		accept string
		status int
	}{
		{"text/html;q=0.0", 404}, {"text/html;q=0.000", 404}, {"text/html;q=0.0, */*;q=1", 404},
		{"*/*;q=1, text/html;q=0", 404}, {"text/*;q=0, */*;q=1", 404},
		{"text/*;q=1, text/html;q=0", 404}, {"text/html;q=NaN, */*;q=1", 404},
		{"text/html;q=2", 404}, {"text/html;q=-1", 404}, {"text/html;q=invalid", 404},
		{"application/json", 404}, {"text/*;q=0.5", 200}, {"text/html;q=0.1, */*;q=0", 200},
		{"*/*;q=0, text/html;q=1", 200}, {"text/*;q=0, text/html;q=0.5", 200}, {"", 200},
	} {
		t.Run(test.accept, func(t *testing.T) {
			response := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/about/details", nil)
			request.Header.Set("Accept", test.accept)
			handler.ServeHTTP(response, request)
			require.Equal(t, test.status, response.Code)
		})
	}
}

// M0-R1：哈希资源长期不可变，入口重新校验，字体图标 MIME 独立于宿主机。 / Cache hashed assets immutably while revalidating HTML and supplying built-in MIME types.
func TestM0R1AssetCachingAndBuiltInMIME(t *testing.T) {
	files := testFiles()
	cases := []struct {
		name, kind string
		immutable  bool
	}{
		{"assets/app-Dx43_aBc.js", "text/javascript; charset=utf-8", true},
		{"assets/font-Abcd1234.woff", "font/woff", true}, {"assets/font-Abcd1234.woff2", "font/woff2", true},
		{"assets/logo-Abcd1234.svg", "image/svg+xml", true}, {"favicon.ico", "image/x-icon", false},
		{"_app.config.js", "text/javascript; charset=utf-8", false},
	}
	for _, tc := range cases {
		files[tc.name] = &fstest.MapFile{Data: []byte("test-only resource")}
	}
	old := mime.TypeByExtension(".woff2")
	require.NoError(t, mime.AddExtensionType(".woff2", "application/test-only-wrong-host"))
	t.Cleanup(func() { require.NoError(t, mime.AddExtensionType(".woff2", old)) })
	handler, err := New(files, Options{BasePath: "/"})
	require.NoError(t, err)
	for _, tc := range cases {
		for _, method := range []string{"GET", "HEAD"} {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(method, "/"+tc.name, nil))
			require.Equal(t, 200, response.Code)
			require.Equal(t, tc.kind, response.Header().Get("Content-Type"))
			if tc.immutable {
				require.Equal(t, "public, max-age=31536000, immutable", response.Header().Get("Cache-Control"))
			} else {
				require.NotContains(t, response.Header().Get("Cache-Control"), "immutable")
			}
		}
	}
	for _, target := range []string{"/", "/index.html", "/about/details"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", target, nil))
		require.Equal(t, "no-cache", response.Header().Get("Cache-Control"))
	}
}
