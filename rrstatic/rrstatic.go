/*
Package rrstatic 提供 React Router 框架模式 (ssr: false + prerender) 静态产物
build/client 的 Go 托管能力。

由 Go 服务统一提供 /api 与 React Router 静态页面时, 本包把以下细节收敛为一个
开箱即用的 Handler:

  - /x 与 /x/ 都映射到 x/index.html; 规范地址不带尾斜杠 (与 <Link> 生成的
    地址一致), 非根路径带尾斜杠的页面请求 308 到去掉尾斜杠的地址 (保留 query,
    Location 只下发相对路径)
  - loader 数据 <路径>.data 命中时 Content-Type: text/x-script + 短缓存;
    未命中返回纯 404 绝不回兜底 HTML —— 客户端拿到 HTML 会解析失败,
    只有真 404 才能进错误边界
  - 带扩展名的路径未命中一律 404, 不走兜底; 未注册的 API 前缀返回 JSON 404
  - 页面类未命中回兜底壳 (有 __spa-fallback.html 用它, 否则用根 index.html),
    由客户端按 URL 渲染; DynamicRoutes 非空时只有匹配到的路由回 200,
    其余回同一份兜底 HTML 但状态码 404 (防软 404, 客户端仍能渲染自己的 404 界面)
  - 直接请求 /__spa-fallback.html 返回 404, 兜底壳不作为独立页面暴露
  - /assets/* (带 hash) 长期缓存 + immutable; HTML 用硬化的 no-store
    (防 CDN 缓存旧 HTML 引用已被覆盖的资源); sw.js 强制 no-cache 且缺失时
    绝不回退 HTML
  - 所有 HTML 响应 (预渲染页与兜底壳) 可通过 SEOInject 钩子在写出前注入内容

使用示例:

	h, err := rrstatic.New(rrstatic.Config{
		Root:          "./web/build/client",
		DynamicRoutes: []string{"/orders/:orderId", "/files/*"},
		SEOInject: func(r *http.Request, html []byte) []byte {
			return seo.Render(r.URL.Path, html)
		},
	})
	// 挂为兜底路由: 先匹配 /api 与 sitemap 等特殊路由, 其余全部交给 h
	mux.Handle("/", h)

缓存: New 时遍历一次产物目录建立文件索引, 之后路径解析只查内存; HTML 首次
读盘后留在内存 (总量上限 HTMLCacheMaxBytes)。运行期替换产物目录后需重启进程
或调用 Handler.Reload; 本地开发边构建边看效果时设 DisableCache。
索引区分大小写 (与 Linux 一致), 不展开符号链接目录。

Gin 集成: 返回值是标准 http.Handler, 用 gin.WrapH 挂到 r.NoRoute 即可。

完整文档: https://go-web-utils.czl.net/docs/rrstatic
*/
package rrstatic

import (
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// spaFallbackFile React Router 在 "/" 被预渲染时额外输出的兜底壳 (只渲染根路由)
const spaFallbackFile = "/__spa-fallback.html"

// rootIndex 根首页; 未输出 __spa-fallback.html 时它同时是兜底壳
const rootIndex = "/index.html"

// dataCacheControl loader 数据 .data 的短缓存策略; 文件名不带 hash,
// 发版后最多 max-age + stale-while-revalidate 的时间内可能拿到旧数据
const dataCacheControl = "public, max-age=60, stale-while-revalidate=300"

// htmlNoStore HTML 响应的硬化禁缓存头; 普通 no-cache 会被部分 CDN
// (如 Cloudflare 默认规则) 忽略, 导致旧 HTML 引用已被覆盖的资源
const htmlNoStore = "no-store, no-cache, must-revalidate, max-age=0"

// Config Handler 配置
type Config struct {
	// Root React Router 构建产物目录 (build/client), 必填
	Root string
	// DynamicRoutes 未预渲染、由客户端按 URL 渲染的路由, 写法同 React Router
	// 路由模式: "/orders/:orderId"、可选段 "/:lang?/docs"、末尾 "*" 通配其后
	// 所有段 (含零段); 静态段大小写不敏感。
	// 为空: 所有页面类未命中都回兜底壳 + 200 (纯后台 SPA);
	// 非空: 匹配到的回 200, 未匹配的回同一份兜底壳 + 404 (防软 404)
	DynamicRoutes []string
	// SEOInject 可选的 HTML 注入钩子, 在写出任何 HTML 前调用 (含兜底壳);
	// 注入内容必须自行完成 HTML 转义。
	// 入参 html 是所有请求共享的缓存, 禁止原地改写其中的字节, 必须返回新切片
	// (bytes.Replace / bytes.ReplaceAll / append 均满足)
	SEOInject func(r *http.Request, html []byte) []byte
	// APIPrefixes 命中这些前缀且未被外层路由处理的请求返回 JSON 404,
	// 不落页面兜底; 零值默认 ["/api/"], 显式传空 slice 可关闭
	APIPrefixes []string
	// DisableCache 关闭文件索引与 HTML 缓存, 每次请求读盘; 用于本地开发时
	// 前端反复重新构建的场景, 生产环境保持 false
	DisableCache bool
	// HTMLCacheMaxBytes HTML 内存缓存的总量上限; 零值默认 64MB, 负值关闭
	// HTML 缓存 (文件索引仍生效)。达到上限后新页面每次读盘, 不做淘汰
	HTMLCacheMaxBytes int64
}

// Handler React Router 静态产物托管处理器, 实现 http.Handler
type Handler struct {
	cfg    Config
	routes []routePattern
	// snap 产物目录快照; DisableCache 时恒为 nil
	snap atomic.Pointer[snapshot]
}

// New 创建托管处理器; Root 不存在、不是目录或 DynamicRoutes 写法非法时返回错误
func New(cfg Config) (*Handler, error) {
	info, err := os.Stat(cfg.Root)
	if err != nil {
		return nil, fmt.Errorf("rrstatic: root %q: %w", cfg.Root, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("rrstatic: root %q is not a directory", cfg.Root)
	}
	if cfg.APIPrefixes == nil {
		cfg.APIPrefixes = []string{"/api/"}
	}
	routes := make([]routePattern, 0, len(cfg.DynamicRoutes))
	for _, raw := range cfg.DynamicRoutes {
		rp, err := parseRoutePattern(raw)
		if err != nil {
			return nil, err
		}
		routes = append(routes, rp)
	}
	h := &Handler{cfg: cfg, routes: routes}
	if err := h.Reload(); err != nil {
		return nil, err
	}
	return h, nil
}

// Reload 重新遍历产物目录, 整体替换文件索引并清空 HTML 缓存; 运行期替换了
// 构建产物后调用。可与请求处理并发调用, 失败时保留旧快照。
// DisableCache 模式下是空操作
func (h *Handler) Reload() error {
	if h.cfg.DisableCache {
		return nil
	}
	s, err := buildSnapshot(h.cfg.Root, h.cfg.HTMLCacheMaxBytes)
	if err != nil {
		return err
	}
	h.snap.Store(s)
	return nil
}

// fullPath 把相对产物根的斜杠路径换成磁盘路径
func (h *Handler) fullPath(fsPath string) string {
	return filepath.Join(h.cfg.Root, filepath.FromSlash(fsPath))
}

// exists 判断产物中是否存在该文件 (相对产物根、以 "/" 开头的斜杠路径)
func (h *Handler) exists(fsPath string) bool {
	if s := h.snap.Load(); s != nil {
		_, ok := s.files[fsPath]
		return ok
	}
	return fileExists(h.fullPath(fsPath))
}

// readHTML 读取 HTML 文件内容, 有快照时走内存缓存
func (h *Handler) readHTML(fsPath string) ([]byte, error) {
	if s := h.snap.Load(); s != nil {
		return s.readHTML(fsPath, h.fullPath(fsPath))
	}
	return os.ReadFile(h.fullPath(fsPath))
}

// ServeHTTP 解析顺序: API 前缀 JSON 404 → /__spa-fallback.html 404 →
// 直接文件 (不带尾斜杠时) → 非页面类 (带扩展名且无同名目录页) 404 →
// 尾斜杠 308 → 目录 index.html → 兜底壳 (200 或 404, 由 DynamicRoutes 决定)
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// path.Clean 已消除 ".." 穿越与尾斜杠; 额外拒绝反斜杠与 NUL,
	// 防止 Windows 上 filepath 把 "\" 当分隔符导致逃逸
	p := path.Clean("/" + r.URL.Path)
	if strings.ContainsAny(p, "\\\x00") {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}

	// 未注册的 API 路径返回 JSON 404, 不落页面兜底
	for _, prefix := range h.cfg.APIPrefixes {
		if prefix != "" && strings.HasPrefix(p, prefix) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":404,"data":{},"msg":"not found"}`))
			return
		}
	}

	// 兜底壳只作为未命中时的响应体, 不作为独立页面暴露;
	// 大小写不敏感, 防 DisableCache 在大小写不敏感文件系统上被变体绕过
	if strings.EqualFold(p, spaFallbackFile) {
		h.notFound(w, r)
		return
	}

	trailing := p != "/" && strings.HasSuffix(r.URL.Path, "/")
	if !trailing && p != "/" && h.exists(p) {
		h.serveFile(w, r, p)
		return
	}

	// 带扩展名且没有同名目录页的路径 (资源、.data) 未命中一律纯 404;
	// /docs/v1.2 这类段内带点号的预渲染页仍按页面处理
	index := path.Join(p, "index.html")
	if path.Ext(p) != "" && !h.exists(index) {
		h.notFound(w, r)
		return
	}

	if trailing {
		h.redirectCanonical(w, r, p)
		return
	}
	if h.exists(index) {
		h.serveHTML(w, r, index, http.StatusOK)
		return
	}
	h.serveFallback(w, r, p)
}

// serveFile 伺服命中的产物文件; .html 走 serveHTML 以应用 SEOInject 与禁缓存
func (h *Handler) serveFile(w http.ResponseWriter, r *http.Request, fsPath string) {
	if strings.EqualFold(path.Ext(fsPath), ".html") {
		h.serveHTML(w, r, fsPath, http.StatusOK)
		return
	}
	SetHeaders(w, fsPath)
	http.ServeFile(w, r, h.fullPath(fsPath))
}

// redirectCanonical 308 到去掉尾斜杠的规范地址, 保留 query;
// 清空 scheme/host/user, 只下发相对 Location, 防 absolute-form
// 请求携带的外部 Host 变成开放重定向
func (h *Handler) redirectCanonical(w http.ResponseWriter, r *http.Request, p string) {
	u := *r.URL
	u.Scheme, u.Opaque, u.User, u.Host = "", "", nil, ""
	u.Path, u.RawPath = p, ""
	http.Redirect(w, r, u.String(), http.StatusPermanentRedirect)
}

// serveFallback 页面类未命中: 回兜底壳 (__spa-fallback.html, 否则根 index.html);
// DynamicRoutes 为空或匹配到时 200, 否则 404。兜底壳都缺失时纯 404
func (h *Handler) serveFallback(w http.ResponseWriter, r *http.Request, p string) {
	shell := spaFallbackFile
	if !h.exists(shell) {
		shell = rootIndex
		if !h.exists(shell) {
			h.notFound(w, r)
			return
		}
	}
	status := http.StatusNotFound
	if h.isDynamicRoute(p) {
		status = http.StatusOK
	}
	h.serveHTML(w, r, shell, status)
}

// isDynamicRoute DynamicRoutes 为空时恒为 true (纯 SPA), 否则判断是否匹配任一模式
func (h *Handler) isDynamicRoute(p string) bool {
	if len(h.routes) == 0 {
		return true
	}
	for _, rp := range h.routes {
		if rp.match(p) {
			return true
		}
	}
	return false
}

// serveHTML 输出 HTML 页面 (相对产物根的斜杠路径), 应用 SEOInject 钩子与
// 硬化禁缓存策略
func (h *Handler) serveHTML(w http.ResponseWriter, r *http.Request, fsPath string, status int) {
	body, err := h.readHTML(fsPath)
	if err != nil {
		h.notFound(w, r)
		return
	}
	if h.cfg.SEOInject != nil {
		body = h.cfg.SEOInject(r, body)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", htmlNoStore)
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(body)
}

// notFound 纯 404, 不回退 HTML; 带 no-store, 避免 CDN 缓存 404,
// 部署切换期间新资源还未就绪时被缓存的 404 会在切换完成后继续生效
func (h *Handler) notFound(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	http.NotFound(w, r)
}

// SetHeaders 按响应路径分类设置 Content-Type 与缓存头。
// 分类: .data / sw.js / manifest / robots+sitemap / /assets / 普通 .txt /
// 图片字体; 其余交给 http.ServeFile 的默认推断
func SetHeaders(w http.ResponseWriter, urlPath string) {
	lower := strings.ToLower(urlPath)
	switch {
	case strings.HasSuffix(lower, ".data"):
		// React Router 客户端导航请求的 loader 数据 (turbo-stream)
		w.Header().Set("Content-Type", "text/x-script")
		w.Header().Set("Cache-Control", dataCacheControl)
	case lower == "/sw.js":
		// Service Worker 必须实时更新, 且作用域头允许挂根
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Service-Worker-Allowed", "/")
	case lower == "/manifest.json" || strings.HasSuffix(lower, ".webmanifest"):
		w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=300")
	case lower == "/robots.txt" || lower == "/sitemap.xml":
		w.Header().Set("Cache-Control", "public, max-age=3600")
	case strings.HasPrefix(lower, "/assets/"):
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	case strings.HasSuffix(lower, ".txt"):
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	case hasAnySuffix(lower, ".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".svg", ".ico",
		".woff", ".woff2", ".ttf", ".otf"):
		w.Header().Set("Cache-Control", "public, max-age=86400")
	}
}

// hasAnySuffix 判断 s 是否以任一后缀结尾
func hasAnySuffix(s string, suffixes ...string) bool {
	for _, suf := range suffixes {
		if strings.HasSuffix(s, suf) {
			return true
		}
	}
	return false
}
