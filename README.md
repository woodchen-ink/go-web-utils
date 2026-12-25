<div align="center">

# 🔧 go-web-utils

[![Go Reference](https://pkg.go.dev/badge/github.com/woodchen-ink/go-web-utils.svg)](https://pkg.go.dev/github.com/woodchen-ink/go-web-utils)
[![MIT License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go Report Card](https://goreportcard.com/badge/github.com/woodchen-ink/go-web-utils)](https://goreportcard.com/report/github.com/woodchen-ink/go-web-utils)

**一个轻量级、高性能的 Go Web 实用工具库，专注于解决 Web 开发中的常见需求。**

</div>

---

## 🌍 语言 / Language

| [中文](README.md) | [English](README_EN.md) |


---

## 📖 文档

完整文档请访问：https://go-web-utils.czl.net/

## ✨ 特性

- 🚀 **高性能**: 除 `syncsdk` 依赖 `golang.org/x/crypto`、`mdutil` 依赖 goldmark 外，其余包零依赖、纯标准库实现
- 🛡️ **生产就绪**: 完整的测试覆盖和文档

### 包一览

| 包 | 功能 |
|----|------|
| `iputil` | 客户端真实 IP 提取 (主流 CDN/代理)、可信代理模式、IP 校验与 CIDR 匹配 |
| `uautil` | 机器人/爬虫检测与拦截、浏览器检测、HTTP 中间件 |
| `resputil` | 统一 JSON 响应 `{ code, data, msg }`，空数据永不返回 null |
| `timex` | 业务时区显式初始化、自然日/周/月边界、RFC3339 格式化 |
| `cookieutil` | 安全默认值的认证 Cookie (强制 HttpOnly)、CSRF double-submit |
| `cronutil` | 定时任务空轮指数退避、单实例防重叠、去抖聚合队列 |
| `nextstatic` | Next.js 静态导出托管：RSC 头处理、动态路由回退、SEO 注入 |
| `rrstatic` | React Router 框架模式 (`ssr: false` + `prerender`) 产物托管：`.data` 处理、尾斜杠规范化、动态路由兜底防软 404、SEO 注入 |
| `mdutil` | 中文友好的 Markdown 渲染：GFM、加粗/删除线紧贴中文标点生效、中文软换行不出空格、脚注、保留中文的标题 id |
| `syncsdk` | **已弃用，迁到 [czlconnect-sdk](https://github.com/woodchen-ink/czlconnect-sdk)（`go/syncsdk`，只改导入路径）。** CZL Connect 数据同步客户端：离线出站队列、冲突回调、SSE 订阅、附件去重，端到端加密与密钥管理 (`syncsdk/e2e`)，测试用假服务端 (`syncsdk/synctest`) |

## 📦 安装

```bash
go get github.com/woodchen-ink/go-web-utils
```

## 🔒 安全提示

`iputil.GetClientIP` 读取的所有代理/CDN 请求头（`CF-Connecting-IP`、`X-Forwarded-For` 等）都可以被直连客户端伪造。结果用于日志、展示是安全的；用于鉴权、限流、封禁等安全决策时，服务必须部署在可信代理/CDN 之后，且代理层会覆盖（而非透传）这些请求头。

## 🔗 相关链接

- [💻 GitHub 仓库](https://github.com/woodchen-ink/go-web-utils) - 源码和问题反馈
- [📦 pkg.go.dev](https://pkg.go.dev/github.com/woodchen-ink/go-web-utils) - 官方包文档
- [🐛 问题反馈](https://github.com/woodchen-ink/go-web-utils/issues) - Bug 报告和功能请求

## 🤝 贡献

欢迎提交 Issues 和 Pull Requests！

## 📄 许可证

MIT License - 详见 [LICENSE](LICENSE) 文件。
