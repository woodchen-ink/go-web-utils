package mdutil

import (
	"strings"
	"testing"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

func TestRender(t *testing.T) {
	cases := []struct {
		name, md string
		want     []string
		notWant  []string
	}{
		{"加粗紧贴中文标点", "**运费：**按重量计算", []string{"<strong>运费：</strong>按重量计算"}, []string{"**"}},
		{"加粗包住引号", "请看**“重要”**提示", []string{"<strong>“重要”</strong>提示"}, nil},
		{"加粗以句号结尾", "这是**加粗。**后文", []string{"<strong>加粗。</strong>后文"}, nil},
		{"斜体贴中文标点", "中文*斜体，*后文", []string{"<em>斜体，</em>后文"}, nil},
		{"删除线贴中文", "价格~~旧价：~~新价", []string{"<del>旧价：</del>新价"}, nil},
		{"中文软换行不出空格", "第一行\n第二行", []string{"第一行第二行"}, nil},
		{"中英文软换行保留空格", "hello\nworld", []string{"hello\nworld"}, nil},
		{"中文标题 id", "## 运费 说明（2026）", []string{`<h2 id="运费-说明2026">`}, nil},
		{"英文标题 id 小写", "## Remote Area Fee", []string{`<h2 id="remote-area-fee">`}, nil},
		{"连字符下划线折叠", "## a -- b_c", []string{`<h2 id="a-b-c">`}, nil},
		{"重复标题 id", "## 说明\n\n## 说明\n\n## 说明", []string{`id="说明"`, `id="说明-1"`, `id="说明-2"`}, nil},
		{"纯标点标题", "## ？？", []string{`<h2 id="section">`}, nil},
		{"脚注", "正文[^1]\n\n[^1]: 注释", []string{`class="footnotes"`, `href="#fn:1"`}, nil},
		{"任务列表", "- [x] 已完成\n- [ ] 未完成", []string{`type="checkbox"`, "checked"}, nil},
		{"表格", "| a | b |\n|---|---|\n| 1 | 2 |", []string{"<table>", "<td>1</td>"}, nil},
		{"自动链接", "见 https://example.com 说明", []string{`<a href="https://example.com">`}, nil},
		{"默认不输出内嵌 HTML", `<a href="/contact" data-x>客服</a>`, []string{"raw HTML omitted"}, []string{"data-x"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Render(c.md)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range c.want {
				if !strings.Contains(got, w) {
					t.Errorf("want %q in\n%s", w, got)
				}
			}
			for _, w := range c.notWant {
				if strings.Contains(got, w) {
					t.Errorf("unexpected %q in\n%s", w, got)
				}
			}
		})
	}
}

func TestRenderIDsPerCall(t *testing.T) {
	for i := 0; i < 2; i++ {
		got, err := Render("## 说明")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(got, `id="说明"`) {
			t.Fatalf("call %d: id 上下文未隔离: %s", i, got)
		}
	}
}

func TestWithUnsafe(t *testing.T) {
	got, err := New(WithUnsafe()).Render(`<a href="/contact" data-czl-support>客服</a>`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "data-czl-support") {
		t.Errorf("内嵌 HTML 被过滤: %s", got)
	}
}

// lazyImages 测试用扩展: 图片加 loading=lazy
type lazyImages struct{}

func (lazyImages) Extend(m goldmark.Markdown) {
	m.Parser().AddOptions(parser.WithASTTransformers(util.Prioritized(lazyImages{}, 100)))
}

func (lazyImages) Transform(doc *ast.Document, _ text.Reader, _ parser.Context) {
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if img, ok := n.(*ast.Image); ok && entering {
			img.SetAttributeString("loading", "lazy")
		}
		return ast.WalkContinue, nil
	})
}

func TestWithExtensions(t *testing.T) {
	got, err := New(WithExtensions(lazyImages{})).Render("![图](/a.png) **运费：**说明")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{`loading="lazy"`, "<strong>运费：</strong>"} {
		if !strings.Contains(got, w) {
			t.Errorf("want %q in %s", w, got)
		}
	}
}
