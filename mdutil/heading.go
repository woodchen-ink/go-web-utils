package mdutil

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/yuin/goldmark/ast"
)

// headingIDs 标题 id 生成器; goldmark 自带的只留 ASCII, 中文标题会全变成 heading-N。
// 前端文章目录直接读渲染结果里的 id, 规则变动会让已有锚点链接失效
type headingIDs struct {
	used map[string]bool
}

func newHeadingIDs() *headingIDs {
	return &headingIDs{used: map[string]bool{}}
}

// Generate 由标题文字生成 id: 保留字母与数字, 空白 / - / _ 折成单个 -, 其余标点去掉, 转小写, 重名追加 -1 -2
func (h *headingIDs) Generate(value []byte, _ ast.NodeKind) []byte {
	var b strings.Builder
	dash := false
	for _, r := range string(value) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(unicode.ToLower(r))
		case unicode.IsSpace(r) || r == '-' || r == '_':
			dash = true
		}
	}
	base := b.String()
	if base == "" {
		base = "section"
	}
	id := base
	for i := 1; h.used[id]; i++ {
		id = base + "-" + strconv.Itoa(i)
	}
	h.used[id] = true
	return []byte(id)
}

// Put 记录显式指定的 id ({#id} 语法), 避免自动 id 与之重名
func (h *headingIDs) Put(value []byte) {
	h.used[string(value)] = true
}
