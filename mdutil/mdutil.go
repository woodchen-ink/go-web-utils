/*
Package mdutil 提供中文友好的 Markdown → HTML 渲染 (基于 goldmark)。

默认能力:
  - GFM: 表格、任务列表、自动链接、删除线
  - 加粗 / 斜体 / 删除线紧贴中文标点也生效 (goldmark-cjk-friendly), 如 **运费：**说明
  - 两个中文字符之间的段内换行不渲染成空格
  - 脚注
  - 标题自动 id: 保留中英文字母与数字, 空白与连字符折成单个 -, 其余标点去掉, 英文转小写,
    重名追加 -1 -2, 全是标点时用 section

默认不输出内嵌 HTML (替换为注释); 内容只有站点管理员能写时用 WithUnsafe 放开。

使用示例:

	html, err := mdutil.Render("**运费：**按重量计算")

	// 允许内嵌 HTML, 并叠加代码高亮等扩展
	var md = mdutil.New(mdutil.WithUnsafe(), mdutil.WithExtensions(highlighting.Highlighting))
	html, err := md.Render(src)

完整文档: https://go-web-utils.czl.net/docs/mdutil
*/
package mdutil

import (
	"bytes"

	cjkfriendly "github.com/tats-u/goldmark-cjk-friendly/v2"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
)

// Renderer Markdown 渲染器; 创建后只读, 可并发使用
type Renderer struct {
	md goldmark.Markdown
}

// Option 渲染器选项
type Option func(*config)

type config struct {
	unsafe     bool
	extensions []goldmark.Extender
}

// WithUnsafe 原样输出内嵌 HTML 与危险链接 (javascript: 等); 只用于可信作者写的内容
func WithUnsafe() Option {
	return func(c *config) { c.unsafe = true }
}

// WithExtensions 在默认扩展之后追加 goldmark 扩展 (代码高亮、AST 改写等);
// 扩展里设置的 parser / renderer 选项在默认配置之后生效
func WithExtensions(exts ...goldmark.Extender) Option {
	return func(c *config) { c.extensions = append(c.extensions, exts...) }
}

// New 按默认配置创建渲染器, opts 在其上叠加
func New(opts ...Option) *Renderer {
	var c config
	for _, o := range opts {
		o(&c)
	}
	exts := []goldmark.Extender{
		extension.Table, extension.Linkify, extension.TaskList,
		// 替代 extension.Strikethrough, 同时放宽强调规则: CommonMark 默认规则下 **运费：**说明 会原样输出星号
		cjkfriendly.CJKFriendlyEmphasisAndStrikethrough,
		extension.CJK,
		extension.Footnote,
	}
	var rendererOpts []renderer.Option
	if c.unsafe {
		rendererOpts = append(rendererOpts, html.WithUnsafe())
	}
	return &Renderer{md: goldmark.New(
		goldmark.WithExtensions(append(exts, c.extensions...)...),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		goldmark.WithRendererOptions(rendererOpts...),
	)}
}

// Render Markdown 转 HTML; 每次调用使用独立的标题 id 去重上下文
func (r *Renderer) Render(md string) (string, error) {
	var buf bytes.Buffer
	ctx := parser.NewContext(parser.WithIDs(newHeadingIDs()))
	if err := r.md.Convert([]byte(md), &buf, parser.WithContext(ctx)); err != nil {
		return "", err
	}
	return buf.String(), nil
}

var defaultRenderer = New()

// Render 用默认配置 (不输出内嵌 HTML) 渲染 Markdown
func Render(md string) (string, error) {
	return defaultRenderer.Render(md)
}
