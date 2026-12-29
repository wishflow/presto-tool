---
name: presto-tool
description: Read one Presto History Server query with the CLI, export a private raw response or a focused DTO, and keep stage, split, and task data at their implemented granularity. / 通过 CLI 只读查询 History Server，导出私有原始响应或所需 DTO，并按实现粒度解释 stage、split、task。
---

# Presto Tool CLI

## 中文

- 用 CLI 做终端查询、脚本调用或需要本地导出时。只读 History Server；不提交 SQL、不取消查询、不提供 Scheduler 状态或实时轮询。
- query_ref 使用规范 query ID，或 path 以 query.html 结尾的绝对 HTTP(S) 链接。链接支持 queryId、query_id、id、query、q 参数或 UI 裸 ID 形式。
- 配置文件是 ~/.config/presto-tool/config.toml。无 server_url 时，ID 查询需要 --server；query.html 链接可推断基址。优先级为 --server、链接基址、配置值；timeout 优先级为 --timeout、配置值、30s。
- 常用命令：

      presto-tool query "$QUERY_REF"
      presto-tool plan "$QUERY_REF"
      presto-tool stages "$QUERY_REF" --page 1 --page-size 50
      presto-tool splits "$QUERY_REF" --page 1 --page-size 50
      presto-tool tasks "$QUERY_REF" --page 1 --page-size 50

- query 命令只导出完整原始 History JSON；stdout manifest 仅含简要状态和导出字段，不是 summary DTO。默认把完整 query JSON 或所选 DTO 写到权限为 0600 的本地文件。仅在明确需要时使用 --stdout；输出可能含 SQL 或 query metadata。
- stages 是 outputStage 及递归 subStages；splits 仅保留每阶段的 split 分布统计，不含单条 split；tasks 每条是一项 task，不是 split。driver 数不是 split 数。CLI tasks page-size 默认 50、上限 200；stages/splits 上限 100。
- History state 不代表 Scheduler state。404 最多请求三次；其他 HTTP 状态和超时不重试。缺失 outputStage 时保留 null/空列表并解释 warning，不要补造数据。
- 如 agent 只需选定 sections，使用 presto-tool-mcp skill。不要把原始导出、query_ref 或服务器地址写入提交或非受控记录。

安装到 Pi、Codex 或 OpenCode：presto-tool install --agent <pi|codex|opencode> --mode cli。确保 ~/.local/bin 在 agent 的 PATH 中，或使用二进制绝对路径。

## English

- Use the CLI for terminal queries, shell scripts, or private local exports. It only reads History Server data; it does not submit SQL, cancel queries, report Scheduler state, or poll live tasks.
- query_ref is a canonical query ID or an absolute HTTP(S) URL ending in query.html. Links support queryId, query_id, id, query, or q parameters, plus the UI bare-ID form.
- Configuration lives in ~/.config/presto-tool/config.toml. An ID needs --server when server_url is unset; a query.html link can supply the base URL. Server precedence is --server, link-derived base, then config. Timeout precedence is --timeout, config, then 30s.
- Common commands:

      presto-tool query "$QUERY_REF"
      presto-tool plan "$QUERY_REF"
      presto-tool stages "$QUERY_REF" --page 1 --page-size 50
      presto-tool splits "$QUERY_REF" --page 1 --page-size 50
      presto-tool tasks "$QUERY_REF" --page 1 --page-size 50

- The query command exports only the complete raw History JSON; its stdout manifest has brief state and export fields, not the summary DTO. By default, write the full query JSON or selected DTO to a local file with mode 0600. Use --stdout only when the payload is needed; it may contain SQL or query metadata.
- stages walks outputStage and recursive subStages. splits retains per-stage distribution statistics, not individual split records. Each tasks item is one task, not a split. Driver counts are not split counts. CLI task page-size defaults to 50 and is capped at 200; stages/splits are capped at 100.
- History state is not Scheduler state. HTTP 404 is retried up to three requests; other HTTP statuses and timeouts are not retried. Preserve nulls and empty lists when outputStage is missing; do not invent data.
- Use the presto-tool-mcp skill when an agent only needs selected sections. Do not put raw exports, query_ref values, or server addresses in commits or uncontrolled records.

Install for Pi, Codex, or OpenCode with presto-tool install --agent <pi|codex|opencode> --mode cli. Ensure ~/.local/bin is on the agent PATH or call the binary by absolute path.
