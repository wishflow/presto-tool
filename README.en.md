# presto-tool

A read-only CLI and MCP client for Presto History Server query data. Use the CLI for terminal work and private local exports; use MCP when an agent needs selected normalized sections. The tool does not submit SQL, cancel queries, or manage authentication state.

Language entry points: [中文文档](docs/zh/README.md) · [English docs](docs/en/README.md)

## Quickstart

Go 1.25 or a compatible version is required. Set $HISTORY_SERVER_URL and $QUERY_REF in your local shell to an authorized History Server base URL and either a canonical query ID or a query.html link. The program does not read these environment variables on its own.

    go build -o /tmp/presto-tool ./cmd/presto-tool
    /tmp/presto-tool config set server_url "$HISTORY_SERVER_URL"
    /tmp/presto-tool query "$QUERY_REF"

By default, the CLI writes the complete compact History JSON to a private local export file and prints a small manifest to stdout. To inspect a normalized DTO:

    /tmp/presto-tool plan "$QUERY_REF" --stdout

Install an agent integration:

    /tmp/presto-tool install --agent pi --mode mcp

--agent accepts pi, codex, or opencode; --mode accepts cli or mcp. The installer copies the binary to ~/.local/bin/presto-tool, installs the matching skill, and, in MCP mode, merges one server entry.

## Choose an entry point

| Entry point | Use it for | Default output |
| --- | --- | --- |
| CLI | Manual inspection, shell scripts, or saving the raw response or one DTO | Private JSON export plus a small stdout manifest |
| MCP | An agent that needs summary, plan, stages, split distributions, or a task timeline | Requested DTO sections, warnings, and the raw JSON export path |

Each call reads one query snapshot from the History Server; call again to refresh. Split output contains per-stage aggregated distribution statistics, not individual split records.

## Documentation

- [Documentation index and guide](docs/en/README.md)
- [Setup and troubleshooting](docs/en/guide.md)
- [Agent skills](skills/cli/presto-tool/SKILL.md) and [MCP skill](skills/mcp/presto-tool/SKILL.md)

For Chinese, use [README.md](README.md) and the parallel [docs/zh](docs/zh/README.md) tree.
