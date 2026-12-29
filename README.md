# presto-tool

只读读取 Presto History Server 查询信息的 CLI 和 MCP 工具。CLI 适合终端检查和本地导出；MCP 适合 agent 按需读取结构化 section。工具不提交 SQL、不取消查询，也不管理认证状态。

语言入口： [中文文档](docs/zh/README.md) · [English docs](docs/en/README.md)

## 快速开始

需要 Go 1.25 或兼容版本。先在本地 shell 中设置 $HISTORY_SERVER_URL 和 $QUERY_REF，分别指向有权访问的 History Server 基址和规范 query ID 或 query.html 链接；工具不会自动读取这两个环境变量。

    go build -o /tmp/presto-tool ./cmd/presto-tool
    /tmp/presto-tool config set server_url "$HISTORY_SERVER_URL"
    /tmp/presto-tool query "$QUERY_REF"

默认查询会把完整紧凑 History JSON 写入权限受限的本地导出文件，并在 stdout 输出小清单。要查看经过归一化的 DTO：

    /tmp/presto-tool plan "$QUERY_REF" --stdout

安装本地 agent 集成：

    /tmp/presto-tool install --agent pi --mode mcp

--agent 支持 pi、codex、opencode；--mode 支持 cli、mcp。安装器把二进制复制到 ~/.local/bin/presto-tool，放置相应 skill；MCP 模式还会合并一个 server 配置项。

## 选择入口

| 入口 | 适合场景 | 默认返回 |
| --- | --- | --- |
| CLI | 人工排查、脚本调用、保存原始响应或某个 DTO | 私有 JSON 导出文件和 stdout 小清单 |
| MCP | agent 只需概要、计划、阶段、split 分布或 task 时间线 | 请求的 DTO sections、warnings、原始 JSON 导出路径 |

每次调用读取一份 History Server query 快照；再次调用可刷新。split 输出是逐阶段的汇总分布统计，不包含单条 split 记录。

## 文档

- [文档目录与功能指南](docs/zh/README.md)
- [快速安装与常见问题](docs/zh/guide.md)
- [Agent skills](skills/cli/presto-tool/SKILL.md)、[MCP skill](skills/mcp/presto-tool/SKILL.md)

英文入口及相同目录见 [README.en.md](README.en.md)。
