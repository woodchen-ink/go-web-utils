package rrstatic

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// rrBuildFiles 按 react-router 8.5.3 (ssr: false, prerender: ["/", "/about",
// "/docs/intro"], 另有未预渲染的 /orders/:orderId) 的实测 build/client 结构
var rrBuildFiles = map[string]string{
	"index.html":              "<html><head>__SEO__</head><body>home</body></html>",
	"about/index.html":        "<html><head>__SEO__</head><body>about</body></html>",
	"docs/intro/index.html":   "<html><body>docs-intro</body></html>",
	"docs/intro.data":         `[{"_1":2},"loader-data"]`,
	"__spa-fallback.html":     "<html><head>__SEO__</head><body>spa-shell</body></html>",
	"assets/root-AbC123.js":   "console.log(1)",
	"assets/root-AbC123.css":  "body{}",
	"assets/logo-XyZ789.svg":  "<svg/>",
	"favicon.ico":             "ico",
	"robots.txt":              "User-agent: *",
	"sitemap.xml":             "<urlset/>",
	"sw.js":                   "self.addEventListener('fetch',()=>{})",
	"manifest.webmanifest":    "{}",
	"docs/v1.2/index.html":    "<html>dotted-page</html>",
	"ads.txt":                 "google.com, pub-0",
	"fonts/inter-latin.woff2": "font",
}

// buildClientTree 在临时目录写入产物; drop 列出的文件不写
// (用于构造 "/" 未预渲染、没有 __spa-fallback.html 的形态)
func buildClientTree(t *testing.T, drop ...string) string {
	t.Helper()
	root := t.TempDir()
	skip := make(map[string]bool, len(drop))
	for _, d := range drop {
		skip[d] = true
	}
	for rel, content := range rrBuildFiles {
		if skip[rel] {
			continue
		}
		writeClientFile(t, root, rel, content)
	}
	return root
}

// writeClientFile 在产物目录内写入文件, 也用于模拟运行期发布新产物
func writeClientFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newTestHandler(t *testing.T, cfg Config) *Handler {
	t.Helper()
	h, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return h
}

func get(h http.Handler, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", target, nil))
	return rec
}

func TestNewValidates(t *testing.T) {
	if _, err := New(Config{Root: "/not/exist/dir"}); err == nil {
		t.Error("不存在的 Root 应报错")
	}
	root := buildClientTree(t)
	for _, bad := range []string{"/files/*/x", "/files/a*", "/:", "/?"} {
		if _, err := New(Config{Root: root, DynamicRoutes: []string{bad}}); err == nil {
			t.Errorf("非法路由模式 %q 应报错", bad)
		}
	}
}

func TestPrerenderedPages(t *testing.T) {
	h := newTestHandler(t, Config{Root: buildClientTree(t)})

	tests := []struct {
		target string
		want   string
	}{
		{"/", "home"},
		{"/about", "about"},
		{"/docs/intro", "docs-intro"},
		{"/docs/v1.2", "dotted-page"},
		{"/about?x=1", "about"},
	}
	for _, tt := range tests {
		rec := get(h, tt.target)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), tt.want) {
			t.Errorf("%s: got %d %q, want 200 containing %q", tt.target, rec.Code, rec.Body.String(), tt.want)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
			t.Errorf("%s: Content-Type = %q", tt.target, ct)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != htmlNoStore {
			t.Errorf("%s: HTML 应硬化禁缓存, got %q", tt.target, cc)
		}
	}
}

func TestTrailingSlashRedirect(t *testing.T) {
	h := newTestHandler(t, Config{Root: buildClientTree(t), DynamicRoutes: []string{"/orders/:orderId"}})

	tests := []struct {
		name   string
		target string
		code   int
		loc    string
	}{
		{"预渲染页", "/about/", http.StatusPermanentRedirect, "/about"},
		{"保留 query", "/docs/intro/?tab=a&b=2", http.StatusPermanentRedirect, "/docs/intro?tab=a&b=2"},
		{"段内带点号的预渲染页", "/docs/v1.2/", http.StatusPermanentRedirect, "/docs/v1.2"},
		{"将走兜底的动态路由", "/orders/42/", http.StatusPermanentRedirect, "/orders/42"},
		{"将走 404 兜底的页面", "/nope/", http.StatusPermanentRedirect, "/nope"},
		{"根路径不重定向", "/", http.StatusOK, ""},
		{"资源带尾斜杠不重定向", "/favicon.ico/", http.StatusNotFound, ""},
		{".data 带尾斜杠不重定向", "/docs/intro.data/", http.StatusNotFound, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := get(h, tt.target)
			if rec.Code != tt.code {
				t.Fatalf("%s: code = %d, want %d", tt.target, rec.Code, tt.code)
			}
			if loc := rec.Header().Get("Location"); loc != tt.loc {
				t.Errorf("%s: Location = %q, want %q", tt.target, loc, tt.loc)
			}
		})
	}
}

func TestRedirectStripsAbsoluteForm(t *testing.T) {
	h := newTestHandler(t, Config{Root: buildClientTree(t)})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "http://evil.example/about/", nil))
	if rec.Code != http.StatusPermanentRedirect {
		t.Fatalf("应 308, got %d", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/about" {
		t.Errorf("Location 必须为相对路径, got %q", loc)
	}
}

func TestLoaderData(t *testing.T) {
	h := newTestHandler(t, Config{Root: buildClientTree(t)})

	rec := get(h, "/docs/intro.data")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "loader-data") {
		t.Fatalf(".data 命中异常: %d %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/x-script" {
		t.Errorf(".data Content-Type = %q, want text/x-script", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=60, stale-while-revalidate=300" {
		t.Errorf(".data Cache-Control = %q", cc)
	}

	// 未预渲染路径的 .data 必须是纯 404, 不能回兜底 HTML (客户端会解析失败)
	for _, target := range []string{"/docs/other.data", "/orders/42.data", "/_root.data"} {
		rec = get(h, target)
		if rec.Code != 404 {
			t.Errorf("%s: code = %d, want 404", target, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "<html") {
			t.Errorf("%s: .data 未命中不得返回 HTML: %q", target, rec.Body.String())
		}
	}
}

func TestExtensionMissIs404(t *testing.T) {
	h := newTestHandler(t, Config{Root: buildClientTree(t)}) // DynamicRoutes 为空也不兜底资源

	for _, target := range []string{"/assets/missing-123.js", "/foo.png", "/about/index.css", "/wp-login.php"} {
		rec := get(h, target)
		if rec.Code != 404 || strings.Contains(rec.Body.String(), "<html") {
			t.Errorf("%s: got %d %q, want 纯 404", target, rec.Code, rec.Body.String())
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s: 404 应带 no-store, got %q", target, cc)
		}
	}
}

func TestFallbackEmptyDynamicRoutes(t *testing.T) {
	h := newTestHandler(t, Config{Root: buildClientTree(t)})

	for _, target := range []string{"/orders/42", "/settings/profile", "/anything"} {
		rec := get(h, target)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "spa-shell") {
			t.Errorf("%s: 纯 SPA 应回兜底壳 + 200, got %d %q", target, rec.Code, rec.Body.String())
		}
		if cc := rec.Header().Get("Cache-Control"); cc != htmlNoStore {
			t.Errorf("%s: 兜底壳应硬化禁缓存, got %q", target, cc)
		}
	}
}

func TestFallbackWithDynamicRoutes(t *testing.T) {
	h := newTestHandler(t, Config{
		Root:          buildClientTree(t),
		DynamicRoutes: []string{"/orders/:orderId", "/files/*", "/:lang?/help", "/docs/*"},
	})

	tests := []struct {
		target string
		code   int
	}{
		{"/orders/42", 200},
		{"/ORDERS/42", 200},   // 静态段大小写不敏感, 同 React Router 默认
		{"/orders", 404},      // 缺少动态段
		{"/orders/42/x", 404}, // 多出一段
		{"/files", 200},       // 末尾 * 含零段
		{"/files/a/b/c", 200},
		{"/help", 200},
		{"/en/help", 200},
		{"/en/zh/help", 404},
		{"/docs/other", 200}, // 预渲染页同级的未预渲染页走兜底
		{"/nope", 404},
	}
	for _, tt := range tests {
		rec := get(h, tt.target)
		if rec.Code != tt.code {
			t.Errorf("%s: code = %d, want %d", tt.target, rec.Code, tt.code)
		}
		// 404 也必须回同一份兜底 HTML, 客户端据此渲染自己的 404 界面
		if !strings.Contains(rec.Body.String(), "spa-shell") {
			t.Errorf("%s: 应返回兜底壳, got %q", tt.target, rec.Body.String())
		}
	}

	// 预渲染页不受 DynamicRoutes 影响
	if rec := get(h, "/about"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "about") {
		t.Errorf("/about: got %d", rec.Code)
	}
}

func TestFallbackUsesRootIndexWithoutSPAFallbackFile(t *testing.T) {
	// "/" 未预渲染时 React Router 不输出 __spa-fallback.html, 根 index.html 即兜底壳
	root := buildClientTree(t, "__spa-fallback.html", "index.html")
	writeClientFile(t, root, "index.html", "<html><head>__SEO__</head><body>root-shell</body></html>")
	h := newTestHandler(t, Config{Root: root, DynamicRoutes: []string{"/orders/:orderId"}})

	if rec := get(h, "/orders/42"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "root-shell") {
		t.Errorf("匹配路由应回根 index.html + 200, got %d %q", rec.Code, rec.Body.String())
	}
	if rec := get(h, "/nope"); rec.Code != 404 || !strings.Contains(rec.Body.String(), "root-shell") {
		t.Errorf("未匹配应回根 index.html + 404, got %d %q", rec.Code, rec.Body.String())
	}
}

func TestFallbackMissingShell(t *testing.T) {
	h := newTestHandler(t, Config{Root: buildClientTree(t, "__spa-fallback.html", "index.html")})
	if rec := get(h, "/orders/42"); rec.Code != 404 {
		t.Errorf("兜底壳都缺失时应纯 404, got %d", rec.Code)
	}
}

func TestSPAFallbackFileNotExposed(t *testing.T) {
	h := newTestHandler(t, Config{Root: buildClientTree(t)})

	for _, target := range []string{"/__spa-fallback.html", "/__SPA-FALLBACK.html", "/__spa-fallback.html/"} {
		rec := get(h, target)
		if rec.Code != 404 || strings.Contains(rec.Body.String(), "spa-shell") {
			t.Errorf("%s: 兜底壳不得直接暴露, got %d %q", target, rec.Code, rec.Body.String())
		}
	}
}

func TestCacheHeaders(t *testing.T) {
	h := newTestHandler(t, Config{Root: buildClientTree(t)})

	tests := []struct {
		target string
		cc     string
		ct     string // 空表示不校验
	}{
		{"/assets/root-AbC123.js", "public, max-age=31536000, immutable", ""},
		{"/assets/root-AbC123.css", "public, max-age=31536000, immutable", ""},
		{"/assets/logo-XyZ789.svg", "public, max-age=31536000, immutable", ""},
		{"/favicon.ico", "public, max-age=86400", ""},
		{"/fonts/inter-latin.woff2", "public, max-age=86400", ""},
		{"/robots.txt", "public, max-age=3600", "text/plain; charset=utf-8"},
		{"/sitemap.xml", "public, max-age=3600", ""},
		{"/manifest.webmanifest", "public, max-age=300", "application/manifest+json; charset=utf-8"},
		{"/sw.js", "no-cache", "application/javascript; charset=utf-8"},
		{"/ads.txt", "", "text/plain; charset=utf-8"},
	}
	for _, tt := range tests {
		rec := get(h, tt.target)
		if rec.Code != 200 {
			t.Errorf("%s: code = %d", tt.target, rec.Code)
			continue
		}
		if cc := rec.Header().Get("Cache-Control"); cc != tt.cc {
			t.Errorf("%s: Cache-Control = %q, want %q", tt.target, cc, tt.cc)
		}
		if tt.ct != "" {
			if ct := rec.Header().Get("Content-Type"); ct != tt.ct {
				t.Errorf("%s: Content-Type = %q, want %q", tt.target, ct, tt.ct)
			}
		}
	}

	if rec := get(h, "/sw.js"); rec.Header().Get("Service-Worker-Allowed") != "/" {
		t.Error("sw.js 应带 Service-Worker-Allowed: /")
	}
}

func TestMissingServiceWorkerIs404(t *testing.T) {
	h := newTestHandler(t, Config{Root: buildClientTree(t, "sw.js")})
	rec := get(h, "/sw.js")
	if rec.Code != 404 || strings.Contains(rec.Body.String(), "<html") {
		t.Errorf("sw.js 缺失必须纯 404, got %d %q", rec.Code, rec.Body.String())
	}
}

func TestSEOInject(t *testing.T) {
	var paths []string
	h := newTestHandler(t, Config{
		Root:          buildClientTree(t),
		DynamicRoutes: []string{"/orders/:orderId"},
		SEOInject: func(r *http.Request, html []byte) []byte {
			paths = append(paths, r.URL.Path)
			return []byte(strings.ReplaceAll(string(html), "__SEO__", "<title>"+r.URL.Path+"</title>"))
		},
	})

	tests := []struct {
		target string
		code   int
	}{
		{"/about", 200},
		{"/orders/42", 200}, // 兜底壳
		{"/nope", 404},      // 404 兜底壳
	}
	for _, tt := range tests {
		rec := get(h, tt.target)
		if rec.Code != tt.code || !strings.Contains(rec.Body.String(), "<title>"+tt.target+"</title>") {
			t.Errorf("%s: SEOInject 未作用, got %d %q", tt.target, rec.Code, rec.Body.String())
		}
	}

	// 非 HTML 响应不调用钩子
	paths = nil
	get(h, "/docs/intro.data")
	get(h, "/assets/root-AbC123.js")
	if len(paths) != 0 {
		t.Errorf("非 HTML 响应不应调用 SEOInject, got %v", paths)
	}
}

func TestSEOInjectAppendKeepsCacheIntact(t *testing.T) {
	n := 0
	h := newTestHandler(t, Config{
		Root: buildClientTree(t),
		SEOInject: func(r *http.Request, html []byte) []byte {
			n++
			return append(html, []byte("<!--"+strings.Repeat("x", n)+"-->")...)
		},
	})

	first := get(h, "/orders/1").Body.String()
	second := get(h, "/orders/2").Body.String()
	if !strings.HasSuffix(first, "</html><!--x-->") || !strings.HasSuffix(second, "</html><!--xx-->") {
		t.Errorf("钩子 append 污染了缓存: first=%q second=%q", first, second)
	}
}

func TestAPIPrefixJSON404(t *testing.T) {
	root := buildClientTree(t)

	h := newTestHandler(t, Config{Root: root})
	rec := get(h, "/api/missing")
	if rec.Code != 404 {
		t.Fatalf("API 未命中应 404, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("API 404 Content-Type = %q", ct)
	}
	if body := rec.Body.String(); body != `{"code":404,"data":{},"msg":"not found"}` {
		t.Errorf("API 404 body = %q", body)
	}

	// 自定义前缀; 显式传空 slice 关闭后 /api/ 走页面兜底
	h = newTestHandler(t, Config{Root: root, APIPrefixes: []string{"/v1/"}})
	if rec := get(h, "/v1/x"); rec.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Errorf("自定义前缀未生效: %d", rec.Code)
	}
	h = newTestHandler(t, Config{Root: root, APIPrefixes: []string{}})
	if rec := get(h, "/api/x"); !strings.Contains(rec.Body.String(), "spa-shell") {
		t.Errorf("关闭 APIPrefixes 后应走兜底, got %d %q", rec.Code, rec.Body.String())
	}
}

func TestPathTraversalBlocked(t *testing.T) {
	root := buildClientTree(t)
	secret := filepath.Join(filepath.Dir(root), "secret.txt")
	if err := os.WriteFile(secret, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(secret) })

	h := newTestHandler(t, Config{Root: root})
	for _, target := range []string{"/../secret.txt", "/assets/..%5c..%5csecret.txt"} {
		rec := get(h, target)
		if strings.Contains(rec.Body.String(), "secret") {
			t.Errorf("%s: 路径穿越读到了 Root 外的文件", target)
		}
	}
}

func TestMethodNotAllowed(t *testing.T) {
	h := newTestHandler(t, Config{Root: buildClientTree(t)})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/about", nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST 应 405, got %d", rec.Code)
	}
}

func TestHeadRequest(t *testing.T) {
	h := newTestHandler(t, Config{Root: buildClientTree(t), DynamicRoutes: []string{"/orders/:orderId"}})
	for target, code := range map[string]int{"/about": 200, "/nope": 404} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("HEAD", target, nil))
		if rec.Code != code || rec.Body.Len() != 0 {
			t.Errorf("HEAD %s: got %d body %d bytes, want %d empty", target, rec.Code, rec.Body.Len(), code)
		}
	}
}

func TestSnapshotNeedsReload(t *testing.T) {
	root := buildClientTree(t)
	h := newTestHandler(t, Config{Root: root, DynamicRoutes: []string{"/orders/:orderId"}})

	if rec := get(h, "/about"); !strings.Contains(rec.Body.String(), "about") {
		t.Fatalf("预热失败: %d", rec.Code)
	}
	writeClientFile(t, root, "new/index.html", "<html>new-page</html>")
	writeClientFile(t, root, "about/index.html", "<html>changed</html>")
	writeClientFile(t, root, "new/page.data", "data")

	// 未 Reload: 新文件不可见, 已缓存的 HTML 保持旧内容
	if rec := get(h, "/new"); rec.Code != 404 {
		t.Errorf("Reload 前新页面应 404, got %d", rec.Code)
	}
	if rec := get(h, "/new/page.data"); rec.Code != 404 {
		t.Errorf("Reload 前新 .data 应 404, got %d", rec.Code)
	}
	if rec := get(h, "/about"); !strings.Contains(rec.Body.String(), "about") {
		t.Errorf("Reload 前应返回缓存的旧 HTML, got %q", rec.Body.String())
	}

	if err := h.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if rec := get(h, "/new"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "new-page") {
		t.Errorf("Reload 后新页面应可访问, got %d", rec.Code)
	}
	if rec := get(h, "/new/page.data"); rec.Code != 200 {
		t.Errorf("Reload 后新 .data 应可访问, got %d", rec.Code)
	}
	if rec := get(h, "/about"); !strings.Contains(rec.Body.String(), "changed") {
		t.Errorf("Reload 后应返回新 HTML, got %q", rec.Body.String())
	}
}

func TestDisableCacheReadsDisk(t *testing.T) {
	root := buildClientTree(t)
	h := newTestHandler(t, Config{Root: root, DisableCache: true})

	get(h, "/about")
	writeClientFile(t, root, "new/index.html", "<html>new-page</html>")
	writeClientFile(t, root, "about/index.html", "<html>changed</html>")

	if rec := get(h, "/new"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "new-page") {
		t.Errorf("DisableCache 应立即看到新页面, got %d %q", rec.Code, rec.Body.String())
	}
	if rec := get(h, "/about"); !strings.Contains(rec.Body.String(), "changed") {
		t.Errorf("DisableCache 应立即看到新 HTML, got %q", rec.Body.String())
	}
}

func TestHTMLCacheLimit(t *testing.T) {
	tests := []struct {
		name       string
		maxBytes   int64
		wantCached bool
	}{
		{name: "默认上限内入缓存", maxBytes: 0, wantCached: true},
		{name: "超过上限不入缓存", maxBytes: 4, wantCached: false},
		{name: "负值关闭HTML缓存", maxBytes: -1, wantCached: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := buildClientTree(t)
			h := newTestHandler(t, Config{Root: root, HTMLCacheMaxBytes: tt.maxBytes})

			get(h, "/about")
			writeClientFile(t, root, "about/index.html", "<html>changed</html>")

			cached := !strings.Contains(get(h, "/about").Body.String(), "changed")
			if cached != tt.wantCached {
				t.Errorf("cached = %v, expected %v", cached, tt.wantCached)
			}
		})
	}
}

func TestRoutePatternMatch(t *testing.T) {
	tests := []struct {
		pattern string
		path    string
		want    bool
	}{
		{"/orders/:orderId", "/orders/abc", true},
		{"orders/:orderId", "/orders/abc", true}, // 前导斜杠可省略
		{"/orders/:orderId", "/orders", false},
		{"/orders/:orderId/edit?", "/orders/1", true},
		{"/orders/:orderId/edit?", "/orders/1/edit", true},
		{"/orders/:orderId/edit?", "/orders/1/view", false},
		{"/*", "/", true},
		{"/*", "/a/b", true},
		{"*", "/a", true},
		{"/", "/", true},
		{"/", "/a", false},
		{"/a/:b/c/*", "/a/x/c", true},
		{"/a/:b/c/*", "/a/x/d", false},
	}
	for _, tt := range tests {
		rp, err := parseRoutePattern(tt.pattern)
		if err != nil {
			t.Fatalf("parse %q: %v", tt.pattern, err)
		}
		if got := rp.match(tt.path); got != tt.want {
			t.Errorf("match(%q, %q) = %v, want %v", tt.pattern, tt.path, got, tt.want)
		}
	}
}
