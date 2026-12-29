---
name: presto-tool-mcp
description: Call presto_history_query for selected normalized History Server sections and interpret its private raw export path without confusing stages, split distributions, tasks, or Scheduler state. / 调用 presto_history_query 读取指定的 History Server DTO，并区分阶段、split 分布、task 与 Scheduler 状态。
---

# Presto Tool MCP

## 中文

- 需要 agent 结构化读取时调用唯一工具 presto_history_query；一次调用查询一个 History Server query。
- 必填 query_ref：规范 query ID，或以 query.html 结尾的绝对 HTTP(S) 链接。链接支持 queryId、query_id、id、query、q 或 UI 裸 ID 形式。
- 只传需要的 sections：summary、plan、stages、splits、tasks。省略时只返回 summary。stage_page 和 stage_page_size 同时控制 stages 与 splits，默认 1/50，页大小 1–100；task_page 和 task_page_size 控制 tasks，默认 1/100，页大小 1–200。
- 返回顶层字段为 query_id、query_ref、sections、warnings、raw_export_path。每次调用都会保存完整紧凑 raw JSON；工具响应只包含所选 DTO 和私有导出路径，不会返回完整 raw body。仅在必要且有授权时读取该文件。
- summary 中可空值保持 JSON null；_ms 为毫秒，_bytes 为字节。plan 保留 History plan JSON。stages 遍历 outputStage 树；driver 数不是 split 数。splits 每阶段只保留 split 分布对象，不含单条 split。tasks 一项对应一个 task。
- 工具不是实时接口；不返回 Scheduler 状态、单条 split 或 task 轮询。History state 和 Scheduler state 分开报告。缺失 outputStage 时遵循 warning，不要补造计划或阶段。
- HTTP 404 最多发起三次请求；其他状态和超时不重试。不要自行再次请求原始 API 来补齐未返回 section。

MCP 模式安装到 Pi、Codex 或 OpenCode：presto-tool install --agent <pi|codex|opencode> --mode mcp。

## English

- For structured agent reads, call the only tool, presto_history_query. One call reads one History Server query.
- Required query_ref: a canonical query ID or an absolute HTTP(S) URL ending in query.html. Links support queryId, query_id, id, query, q, or the UI bare-ID form.
- Request only needed sections: summary, plan, stages, splits, tasks. Omitted sections defaults to summary only. stage_page and stage_page_size apply to both stages and splits; defaults are 1/50 and size range is 1–100. task_page and task_page_size apply to tasks; defaults are 1/100 and size range is 1–200.
- The top-level result contains query_id, query_ref, sections, warnings, and raw_export_path. Every call saves the complete compact raw JSON; the tool response contains selected DTOs and the private export path, not the raw body. Read the file only when necessary and authorized.
- Nullable summary values stay JSON null; _ms means milliseconds and _bytes means bytes. plan retains History plan JSON. stages walks the outputStage tree; driver counts are not split counts. splits contains one distribution object per stage, not individual splits. Each tasks item is one task.
- This is not a live endpoint. It does not return Scheduler state, individual splits, or task polling. Report History and Scheduler state separately. Follow warnings when outputStage is missing; do not invent plans or stages.
- HTTP 404 is retried up to three requests; other statuses and timeouts are not retried. Do not fetch the raw API again to fill in unrequested sections.

Install MCP mode for Pi, Codex, or OpenCode with presto-tool install --agent <pi|codex|opencode> --mode mcp.
