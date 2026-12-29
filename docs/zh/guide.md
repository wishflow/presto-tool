# 功能指南

## 1. 能力范围

presto-tool 读取 History Server 中一条 query 资源。常规请求为 GET /ui/api/query/{queryId}，响应压缩成单行 JSON 后用于导出和 DTO 归一化。它不会提交 SQL、取消查询、访问 Scheduler 或登录认证服务。

每次 CLI 命令或 MCP 调用读取一个 query；HTTP 404 会在同一调用内最多重试三次（首次加两次重试）。其他 HTTP 状态和超时不重试。

| 需要 | 使用方式 | 结果 |
| --- | --- | --- |
| 原始 History 响应 | CLI query | 默认私有 JSON 文件和 stdout 清单；显式 --stdout 时把原始 JSON 写到 stdout |
| 单个归一化 section | CLI plan、stages、splits 或 tasks | DTO JSON 文件和 stdout 清单；显式 --stdout 时写出 DTO |
| Agent 选择一个或多个 section | MCP presto_history_query | 请求的 sections、warnings 和原始 JSON 导出路径 |
| Scheduler 状态或实时 task/split 轮询 | 本工具不提供 | 需要另一个有授权的状态来源 |

History Server 返回的是它保存的 query 详情，不是集群实时接口。正在执行的查询可缺少计划、阶段或完整统计；不能据此补造数据。Scheduler state 和 History query state 是两个数据源，必须分别描述。

## 2. 安装与 agent 集成

项目构建需要 Go 1.25 或兼容版本。构建后运行 installer：

    go build -o /tmp/presto-tool ./cmd/presto-tool
    /tmp/presto-tool install --agent pi --mode cli --dry-run
    /tmp/presto-tool install --agent pi --mode cli

将 --agent 换成 codex 或 opencode 可安装到相应 agent；--mode 可选 cli 或 mcp。MCP 模式会额外合并 presto-tool server 配置。dry-run 只输出计划，不写文件。

| Agent | CLI skill 目录 | MCP skill 目录 | MCP 配置 |
| --- | --- | --- | --- |
| Pi | ~/.pi/agent/skills/presto-tool/ | ~/.pi/agent/skills/presto-tool-mcp/ | ~/.pi/agent/mcp.json 的 mcpServers.presto-tool |
| Codex | ~/.codex/skills/presto-tool/ | ~/.codex/skills/presto-tool-mcp/ | ~/.codex/config.toml 的 [mcp_servers.presto-tool] |
| OpenCode | ~/.config/opencode/skills/presto-tool/ | ~/.config/opencode/skills/presto-tool-mcp/ | ~/.config/opencode/opencode.jsonc 或已有 opencode.json 的 mcp.servers.presto-tool |

安装器把当前可执行文件复制到 ~/.local/bin/presto-tool。CLI skill 调用命令时，确保该目录在 agent 的 PATH 中；如果 PATH 不含该目录，可使用绝对路径。MCP 配置直接记录二进制绝对路径。安装器重复执行是幂等的，会保留已有的其他配置项；配置格式错误时停止修改并返回错误。

## 3. 配置和优先级

配置文件为 ~/.config/presto-tool/config.toml，字段只有 server_url、export_dir 和 timeout：

    server_url = "https://<history-server-base>"
    export_dir = "/absolute/path/to/private/exports"
    timeout = "30s"

默认导出目录为 ~/.local/share/presto-tool/exports，默认 timeout 为 30 秒。server_url 默认未设置。config set 写入单个字段，config show 查看生效值：

    /tmp/presto-tool config set server_url "$HISTORY_SERVER_URL"
    /tmp/presto-tool config set export_dir "$HOME/.local/share/presto-tool/exports"
    /tmp/presto-tool config set timeout 2m
    /tmp/presto-tool config show

变量只是 shell 展开方式；程序没有从环境变量加载配置。server_url 必须是无凭证、无 query、无 fragment 的绝对 HTTP(S) 基址。export_dir 必须是绝对路径；配置中的 $HOME 会展开。timeout 必须是正的 Go duration。

服务地址按以下优先级选择：

1. CLI 或启动 MCP server 时传入的 --server。
2. query.html 链接推断的基址。
3. config.toml 中的 server_url。

只传规范 query ID 时没有链接基址，因此需要 --server 或配置 server_url。timeout 优先级为 --timeout、配置 timeout、默认 30 秒。CLI 和启动 MCP server 都支持 --server 与 --timeout；MCP 工具调用参数本身不包含这两个字段。

## 4. query_ref 格式

query_ref 必须是规范 query ID，或绝对 HTTP(S) URL 且路径以 query.html 结尾。

规范 query ID 以 ASCII 字母或数字开头，之后可含字母、数字、下划线、点、冒号和连字符，长度最多 256 个字符。ID 本身不能含斜线、问号或井号。

query.html 链接支持以下常见形式：

- queryId、query_id、id、query 或 q 参数之一，值为 query ID。
- 裸 ID 作为 query string，例如 query.html?{query-id} 这种 UI 链接形式。

链接中的 server 基址会被推断出来；如果链接的 path 是 /<prefix>/ui/query.html，则基址为 scheme、host 加上 /<prefix>。CLI 的 --server 可覆盖推断值。输入链接不会原样出现在归一化结果中：query_ref 是解析后的 query ID。

## 5. CLI 命令与输出

支持的根命令：

| 命令 | 返回内容 |
| --- | --- |
| query | 完整 History Server 原始 JSON |
| plan | outputStage.plan；不存在时为 null |
| stages | outputStage 和递归 subStages 的阶段 DTO |
| splits | 每个阶段的 split 分布统计 DTO |
| tasks | 所有阶段中的 task 时间线 DTO |
| config show / set | 配置查看或更新 |
| install | 安装 CLI/MCP skill 和 MCP server 项 |
| mcp | 启动 stdio MCP server |

一般调用：

    /tmp/presto-tool query "$QUERY_REF"
    /tmp/presto-tool plan "$QUERY_REF"
    /tmp/presto-tool stages "$QUERY_REF" --page 1 --page-size 50
    /tmp/presto-tool splits "$QUERY_REF" --page 1 --page-size 50
    /tmp/presto-tool tasks "$QUERY_REF" --page 1 --page-size 50

query 默认把完整原始 JSON 写入 export_dir；其他四个查询命令把相应 DTO 写入文件。stdout 默认是一个 JSON 清单，含 query_id、query_ref、state、kind、export_path、bytes 和 warnings。加 --stdout 才把所选完整 payload 写到 stdout。--stdout 路径不会另存导出文件。

CLI --page 默认 1，--page-size 默认 50。stages 和 splits 的页大小范围是 1–100；tasks 的范围是 1–200，默认仍为 50。分页列表结果包含 page、page_size、total 和 items。query 和 plan 不用分页参数。

## 6. MCP 工具和 DTO

唯一工具名为 presto_history_query。输入 schema 只接受以下字段，不接受额外字段：

| 参数 | 默认值 | 范围或作用 |
| --- | --- | --- |
| query_ref | 必填 | 规范 query ID 或 query.html 链接 |
| sections | ["summary"] | summary、plan、stages、splits、tasks 的数组 |
| stage_page | 1 | stages 和 splits 共用的页码 |
| stage_page_size | 50 | stages 和 splits 共用，1–100 |
| task_page | 1 | tasks 页码 |
| task_page_size | 100 | tasks 页大小，1–200 |

一次调用执行一次 query 读取序列，拿到完整 History JSON，并始终把它写入私有 raw JSON 文件。返回对象包含 query_id、query_ref、sections、warnings、raw_export_path。sections 只含请求的 section；省略 sections 时只返回 summary。stage 分页同时影响 stages 和 splits；task 分页只影响 tasks。

| Section | 内容 |
| --- | --- |
| summary | ID、History state、query 类型、query text、source/catalog/schema/resource group、时间、耗时、输入/输出行数与字节、输出阶段和更新信息 |
| plan | History Server plan JSON；缺失时为 JSON null |
| stages | 阶段树摘要：state、done、task_count、driver 数、输入输出统计、CPU 和 wall time |
| splits | 每阶段一个 split_distribution 对象，源自 stageStats.getSplitDistribution |
| tasks | 一条 task 一条记录的时间线，包含状态、节点/host、时间和 driver 计数 |

时长字段以 _ms 结尾，单位毫秒；数据量字段以 _bytes 结尾，单位字节。行数、driver 数、task 数分别保留各自口径。上游缺失、null 或无法解析的可空数值输出 JSON null，不替换成 0。query_id 使用 History 响应 queryId；缺失时使用请求 ID。query_ref 是输入 ID，若输入为 URL 则是从链接解析出的 ID。

## 7. Stage、split 与 task 的数据边界

- 阶段列表从 outputStage 开始，递归遍历所有 subStages。task_count 表示该阶段 tasks 数组的项数。
- total_drivers、queued_drivers、running_drivers 和 completed_drivers 是 Presto driver 计数，不是 split 计数。
- splits 不是单条 split 明细。每阶段只保留 History Server 的 getSplitDistribution 统计对象；源字段缺失时输出 null，源对象为空时保留 {}。
- tasks 列表的粒度是 task。记录从 stage.tasks 读取状态、ID、节点/host、时间和 driver 统计；task 分页只截取记录列表，不截断记录字段。
- 工具没有 split URI、单条 split、实时 task 更新或跨请求快照一致性保证。

如果 outputStage 缺失或为 null，plan 为 null，stages、splits、tasks 都是空列表，summary.output_stage_present 为 false，并产生 missing_output_stage。不要据此推断 query 失败；DDL 或没有输出阶段的查询也可能如此。

## 8. Warnings、状态与常见错误

Warnings 按固定顺序生成：

| Code | 条件 |
| --- | --- |
| missing_output_stage | outputStage 缺失或为 null |
| missing_query_stats | queryStats 与 stats 都缺失或为 null |
| missing_output_plan | outputStage 存在，但 outputStage.plan 和顶层 plan 都缺失或为 null |

History state 只表示 History 响应中的状态，不代表 Scheduler instance state。查询刚进入 Scheduler 后，History 可能短暂返回 404；客户端最多发起三次请求，等待两次分别为 500 ms 和 1 s。持续 404 会返回 HTTP 错误，不会合成状态。其他状态码和超时不重试。

| 错误 | 检查方式 |
| --- | --- |
| History Server URL is not configured | 为 query ID 设置 config server_url 或传 --server；query.html 链接通常可提供基址 |
| query_ref 无效 / URL 不是 query.html | 检查 ID 字符和链接 path；URL 必须是绝对 HTTP(S) |
| HTTP 404 | 校验 ID、History Server 基址和该查询是否已进入 History；工具只进行有界重试 |
| 其他 HTTP 状态 | 检查该 History Server 的可达性和访问策略；客户端不会自动重试 |
| request timed out | 检查网络，按需增加 --timeout 或配置 timeout |
| page size 越界 | CLI stages/splits 设为 1–100，tasks 设为 1–200；MCP 使用对应 page_size 参数 |
| invalid JSON / response exceeded limit | 检查 History Server 响应；单响应上限为 256 MiB |

## 9. 安全导出

默认导出目录权限为 0700，导出文件权限为 0600。权限限制不等于加密。原始响应以及 summary 中的 query text、user、schema 等字段可能属于敏感数据。不要把导出文件、query_ref、服务器地址或包含它们的终端输出提交到仓库或复制到不受控的聊天记录。

CLI 的 --stdout 会把 payload 直接打印到 stdout，shell transcript 或重定向文件可能留存内容。MCP 不把 raw JSON 放在工具返回值中，只返回私有 raw_export_path；只有在必要且授权时才读取这个文件。

工具不保存 Cookie、账号或 token，也不提供登录流程。History Server 必须能从运行 CLI/MCP 的环境直接访问。
