# Usage guide

## 1. Scope

presto-tool reads one query resource from a Presto History Server. The normal request is GET /ui/api/query/{queryId}; the response is compacted to one JSON document for export and DTO normalization. The tool does not submit SQL, cancel queries, query Scheduler state, or sign in to an authentication service.

Each CLI command or MCP call reads one query. HTTP 404 is retried at most three times in the same call (the first request plus two retries). Other HTTP statuses and timeouts are not retried.

| Need | Entry point | Result |
| --- | --- | --- |
| Raw History response | CLI query | Private JSON file and stdout manifest by default; --stdout prints raw JSON directly |
| One normalized section | CLI plan, stages, splits, or tasks | DTO JSON file and stdout manifest; --stdout prints the DTO |
| Agent-selected sections | MCP presto_history_query | Requested sections, warnings, and raw JSON export path |
| Scheduler state or live task/split polling | Not provided here | Use another authorized source |

The History Server returns stored query details, not a live cluster endpoint. A query that is still running may lack a plan, stages, or complete statistics; do not invent missing data. Scheduler state and History query state come from separate sources and must be described separately.

## 2. Install and connect an agent

The project builds with Go 1.25 or a compatible version. Build the binary, then run the installer:

    go build -o /tmp/presto-tool ./cmd/presto-tool
    /tmp/presto-tool install --agent pi --mode cli --dry-run
    /tmp/presto-tool install --agent pi --mode cli

Replace pi with codex or opencode for the other agents. The mode can be cli or mcp. MCP mode also merges a presto-tool server entry. dry-run prints the plan without writing files.

| Agent | CLI skill directory | MCP skill directory | MCP configuration |
| --- | --- | --- | --- |
| Pi | ~/.pi/agent/skills/presto-tool/ | ~/.pi/agent/skills/presto-tool-mcp/ | mcpServers.presto-tool in ~/.pi/agent/mcp.json |
| Codex | ~/.codex/skills/presto-tool/ | ~/.codex/skills/presto-tool-mcp/ | [mcp_servers.presto-tool] in ~/.codex/config.toml |
| OpenCode | ~/.config/opencode/skills/presto-tool/ | ~/.config/opencode/skills/presto-tool-mcp/ | mcp.servers.presto-tool in ~/.config/opencode/opencode.jsonc or an existing opencode.json |

The installer copies the running executable to ~/.local/bin/presto-tool. For CLI skill commands, ensure that directory is on the agent's PATH; otherwise use the absolute path. MCP configuration stores the absolute binary path. Installation is idempotent and preserves other configuration entries; malformed configuration stops the update and returns an error.

## 3. Configuration and precedence

The configuration file is ~/.config/presto-tool/config.toml. Its fields are server_url, export_dir, and timeout:

    server_url = "https://<history-server-base>"
    export_dir = "/absolute/path/to/private/exports"
    timeout = "30s"

The default export directory is ~/.local/share/presto-tool/exports and the default timeout is 30 seconds. server_url is unset by default. config set writes one field; config show displays the effective values:

    /tmp/presto-tool config set server_url "$HISTORY_SERVER_URL"
    /tmp/presto-tool config set export_dir "$HOME/.local/share/presto-tool/exports"
    /tmp/presto-tool config set timeout 2m
    /tmp/presto-tool config show

These variables are expanded by the shell; the program does not load configuration from environment variables. server_url must be an absolute HTTP(S) base URL without credentials, query, or fragment. export_dir must be an absolute path; $HOME is expanded in the config value. timeout must be a positive Go duration.

The server URL is selected in this order:

1. --server passed to the CLI command or MCP server process.
2. Base URL inferred from a query.html link.
3. server_url in config.toml.

A canonical query ID has no inferred server URL, so use --server or configure server_url. Timeout precedence is --timeout, configured timeout, then the 30-second default. The CLI and MCP server process accept --server and --timeout; MCP tool-call arguments do not contain either field.

## 4. query_ref forms

query_ref must be a canonical query ID, or an absolute HTTP(S) URL whose path ends in query.html.

A canonical query ID starts with an ASCII letter or digit. The remaining characters can be letters, digits, underscore, period, colon, or hyphen; the maximum length is 256 characters. An ID cannot contain slash, question mark, or hash characters.

Common query.html links use one of these forms:

- A queryId, query_id, id, query, or q parameter whose value is the query ID.
- A bare ID as the query string, as in the History UI form query.html?{query-id}.

The server base URL is inferred from the link. For a link path /<prefix>/ui/query.html, the base URL is the scheme, host, and /<prefix>. CLI --server overrides the inferred value. The normalized result does not retain the submitted link as query_ref; query_ref is the parsed query ID.

## 5. CLI commands and output

Supported root commands:

| Command | Result |
| --- | --- |
| query | Complete raw History Server JSON |
| plan | outputStage.plan, or null when missing |
| stages | Stage DTOs from outputStage and recursive subStages |
| splits | Per-stage split distribution DTOs |
| tasks | Task timeline DTOs from all stages |
| config show / set | Read or update configuration |
| install | Install a CLI/MCP skill and MCP server entry |
| mcp | Start the stdio MCP server |

Typical calls:

    /tmp/presto-tool query "$QUERY_REF"
    /tmp/presto-tool plan "$QUERY_REF"
    /tmp/presto-tool stages "$QUERY_REF" --page 1 --page-size 50
    /tmp/presto-tool splits "$QUERY_REF" --page 1 --page-size 50
    /tmp/presto-tool tasks "$QUERY_REF" --page 1 --page-size 50

query exports the complete raw JSON by default; the other four query commands export the corresponding DTO. Stdout defaults to a JSON manifest with query_id, query_ref, state, kind, export_path, bytes, and warnings. Add --stdout to print the selected full payload. The --stdout path does not also create an export file.

CLI --page defaults to 1 and --page-size defaults to 50. The page-size range is 1–100 for stages and splits, and 1–200 for tasks; the CLI task page size also defaults to 50. Paginated results contain page, page_size, total, and items. query and plan do not use pagination.

## 6. MCP tool and DTOs

The only tool is presto_history_query. Its input schema accepts these fields and rejects unknown fields:

| Parameter | Default | Range or behavior |
| --- | --- | --- |
| query_ref | Required | Canonical query ID or query.html link |
| sections | ["summary"] | Array of summary, plan, stages, splits, or tasks |
| stage_page | 1 | Shared page for stages and splits |
| stage_page_size | 50 | Shared by stages and splits; 1–100 |
| task_page | 1 | Task page |
| task_page_size | 100 | Task page size; 1–200 |

A call performs one query read sequence, gets the complete History JSON, and always writes it to a private raw JSON file. The result contains query_id, query_ref, sections, warnings, and raw_export_path. sections contains only the requested sections; if omitted, only summary is returned. Stage pagination applies to both stages and splits; task pagination applies only to tasks.

| Section | Contents |
| --- | --- |
| summary | ID, History state, query type and text, source/catalog/schema/resource group, timestamps, durations, input/output rows and bytes, output-stage and update data |
| plan | History Server plan JSON, or JSON null when missing |
| stages | Stage-tree summaries: state, done, task_count, driver counts, input/output statistics, CPU and wall time |
| splits | One split_distribution object per stage, kept from the stageStats.getSplitDistribution field |
| tasks | One timeline row per task, with state, node/host, timestamps, and driver counts |

Duration fields end in _ms and use milliseconds; data-size fields end in _bytes and use bytes. Rows, drivers, and tasks retain their own units. Missing, null, or unparseable nullable source values become JSON null rather than 0. query_id uses queryId from the History response, falling back to the requested ID. query_ref is the input ID, or the ID parsed from an input link.

## 7. Stage, split, and task boundaries

- The stage list starts at outputStage and walks every subStage recursively. task_count is the number of items in that stage's tasks array.
- total_drivers, queued_drivers, running_drivers, and completed_drivers are Presto driver counts, not split counts.
- splits does not contain individual split records. It retains the History Server getSplitDistribution statistic for each stage; a missing source field becomes null and an empty source object stays {}.
- tasks has task-level granularity. Records use stage.tasks for state, ID, node/host, timestamps, and driver statistics. Task pagination selects rows but does not truncate their fields.
- The tool does not provide split URIs, individual split details, live task updates, or a cross-request snapshot consistency guarantee.

If outputStage is missing or null, plan is null, stages/splits/tasks are empty arrays, summary.output_stage_present is false, and missing_output_stage is added. Do not infer query failure from this alone; DDL or a query without an output stage can have this shape.

## 8. Warnings, state, and common errors

Warnings are generated in a fixed order:

| Code | Condition |
| --- | --- |
| missing_output_stage | outputStage is absent or null |
| missing_query_stats | Both queryStats and stats are absent or null |
| missing_output_plan | outputStage exists, but outputStage.plan and top-level plan are absent or null |

History state describes the History response only; it is not Scheduler instance state. After a Scheduler task starts, History may return HTTP 404 briefly. The client makes at most three requests, waiting 500 ms and then 1 second between them. A persistent 404 returns an HTTP error; no state is fabricated. Other HTTP statuses and timeouts are not retried.

| Error | What to check |
| --- | --- |
| History Server URL is not configured | Set config server_url or pass --server for an ID; a query.html link usually supplies the base URL |
| Invalid query_ref / URL is not query.html | Check ID characters and link path; the URL must be absolute HTTP(S) |
| HTTP 404 | Check the ID, History Server base URL, and whether the query has reached History; retries are bounded |
| Other HTTP status | Check History Server reachability and access policy; the client does not retry |
| Request timed out | Check network access and increase --timeout or configured timeout if needed |
| Page size out of range | Use 1–100 for CLI stages/splits and 1–200 for tasks; MCP uses the matching page_size fields |
| Invalid JSON / response exceeded limit | Check the History Server response; the single-response limit is 256 MiB |

## 9. Safe exports

The default export directory mode is 0700 and each export file mode is 0600. These permissions are not encryption. Raw responses and fields such as query text, user, and schema in summary may be sensitive. Do not commit export files, query_ref values, server addresses, or terminal output containing them to a repository or uncontrolled chat transcript.

CLI --stdout prints the payload directly; a shell transcript or redirected file can retain it. MCP does not put raw JSON in its tool result; it returns only private raw_export_path. Read that file only when necessary and authorized.

The tool does not store cookies, accounts, or tokens, and it has no login flow. The History Server must be directly reachable from the environment running the CLI or MCP server.
