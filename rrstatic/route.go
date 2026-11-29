package rrstatic

import (
	"fmt"
	"strings"
)

// segKind 路由模式单段的类型
type segKind int

const (
	segStatic  segKind = iota // 静态段, 如 orders
	segDynamic                // 动态段, 如 :orderId
	segSplat                  // 通配段 *, 只能在末尾
)

// routeSeg 解析后的路由模式单段
type routeSeg struct {
	kind     segKind
	value    string // 静态段文本; 动态段为参数名 (仅用于报错)
	optional bool   // 末尾带 "?" 的可选段 (:lang? / edit?)
}

// routePattern 解析后的 React Router 路由模式
type routePattern struct {
	raw  string
	segs []routeSeg
}

// parseRoutePattern 按 React Router 路由模式语法解析:
// 静态段、":param" 动态段、"?" 后缀可选段、末尾 "*" 通配其后所有段 (含零段)。
// 前导斜杠可省略; "*" 不在末尾或段内混用 "*" 时返回错误
func parseRoutePattern(raw string) (routePattern, error) {
	parts := strings.Split(strings.Trim(raw, "/"), "/")
	segs := make([]routeSeg, 0, len(parts))
	for i, part := range parts {
		if part == "" {
			continue
		}
		if part == "*" {
			if i != len(parts)-1 {
				return routePattern{}, fmt.Errorf("rrstatic: route %q: \"*\" must be the last segment", raw)
			}
			segs = append(segs, routeSeg{kind: segSplat})
			continue
		}
		if strings.Contains(part, "*") {
			return routePattern{}, fmt.Errorf("rrstatic: route %q: \"*\" must be a whole segment", raw)
		}
		seg := routeSeg{kind: segStatic}
		if strings.HasSuffix(part, "?") {
			seg.optional = true
			part = strings.TrimSuffix(part, "?")
		}
		if strings.HasPrefix(part, ":") {
			seg.kind = segDynamic
			part = strings.TrimPrefix(part, ":")
		}
		if part == "" {
			return routePattern{}, fmt.Errorf("rrstatic: route %q: empty segment name", raw)
		}
		seg.value = part
		segs = append(segs, seg)
	}
	return routePattern{raw: raw, segs: segs}, nil
}

// match 判断已清洗的请求路径 (以 "/" 开头, 无尾斜杠) 是否匹配该模式。
// 静态段大小写不敏感, 与 React Router 默认 (caseSensitive: false) 一致
func (rp routePattern) match(p string) bool {
	var parts []string
	for _, s := range strings.Split(p, "/") {
		if s != "" {
			parts = append(parts, s)
		}
	}
	return matchSegs(rp.segs, parts)
}

// matchSegs 递归匹配; 可选段先尝试跳过, 再尝试消费一段
func matchSegs(segs []routeSeg, parts []string) bool {
	if len(segs) == 0 {
		return len(parts) == 0
	}
	seg := segs[0]
	if seg.kind == segSplat {
		return true
	}
	if seg.optional && matchSegs(segs[1:], parts) {
		return true
	}
	if len(parts) == 0 {
		return false
	}
	if seg.kind == segStatic && !strings.EqualFold(seg.value, parts[0]) {
		return false
	}
	return matchSegs(segs[1:], parts[1:])
}
