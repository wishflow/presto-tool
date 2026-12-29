package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/presto-tool/internal/config"
	"example.com/presto-tool/internal/history"
	"example.com/presto-tool/internal/installer"
	"example.com/presto-tool/internal/mcp"
	"github.com/spf13/cobra"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	root := newRootCmd(stdout, stderr)
	root.SetArgs(args)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	root.SetContext(ctx)
	if err := root.Execute(); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func newRootCmd(stdout, stderr io.Writer) *cobra.Command {
	var serverOverride string
	var timeoutOverride time.Duration
	root := &cobra.Command{
		Use:           "presto-tool",
		Short:         "查询 Presto History Server",
		Long:          "读取 Presto History Server 查询详情，默认将完整原始 JSON 私有导出到本地文件。",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return fmt.Errorf("参数错误: %w", err) })
	root.PersistentFlags().StringVar(&serverOverride, "server", "", "本次 History Server URL 覆盖")
	root.PersistentFlags().DurationVar(&timeoutOverride, "timeout", 0, "本次请求超时，默认使用 config.toml")
	store := config.Store{}
	root.AddCommand(
		newQueryCmd(store, "query", "导出完整 History Server JSON", stdout, serverOverrideValue(&serverOverride), &timeoutOverride),
		newQueryCmd(store, "plan", "导出查询计划 DTO", stdout, serverOverrideValue(&serverOverride), &timeoutOverride),
		newQueryCmd(store, "stages", "导出阶段 DTO", stdout, serverOverrideValue(&serverOverride), &timeoutOverride),
		newQueryCmd(store, "splits", "导出 split 分布 DTO", stdout, serverOverrideValue(&serverOverride), &timeoutOverride),
		newQueryCmd(store, "tasks", "导出 task 时间线 DTO", stdout, serverOverrideValue(&serverOverride), &timeoutOverride),
		newConfigCmd(store, stdout),
		newMCPCmd(store, stdout, serverOverrideValue(&serverOverride), &timeoutOverride),
		newInstallCmd(stdout),
	)
	return root
}

// serverOverrideValue lets each command read the one root-level flag value.
func serverOverrideValue(value *string) *string { return value }

func newQueryCmd(store config.Store, name, short string, stdout io.Writer, serverOverride *string, timeoutOverride *time.Duration) *cobra.Command {
	var writeStdout bool
	var page, pageSize int
	command := &cobra.Command{
		Use:   name + " <query-id-or-query.html-link>",
		Short: short,
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runQuery(cmd.Context(), store, args[0], name, *serverOverride, *timeoutOverride, writeStdout, page, pageSize, stdout)
		},
	}
	flags := command.Flags()
	flags.BoolVar(&writeStdout, "stdout", false, "将完整结果写到 stdout；省略时只输出导出清单")
	flags.IntVar(&page, "page", 1, "stages/splits/task DTO 页码")
	flags.IntVar(&pageSize, "page-size", 50, "stages/splits/task DTO 页大小（tasks 最大 200）")
	return command
}

func runQuery(ctx context.Context, store config.Store, queryRef, section, serverOverride string, timeoutOverride time.Duration, writeStdout bool, page, pageSize int, stdout io.Writer) error {
	ref, err := history.ParseQueryRef(queryRef)
	if err != nil {
		return err
	}
	cfg, err := store.Load()
	if err != nil {
		return err
	}
	serverURL := serverOverride
	if serverURL == "" {
		serverURL = ref.ServerURL
	}
	if serverURL == "" {
		serverURL = cfg.ServerURL
	}
	timeout := cfg.Timeout
	if timeoutOverride > 0 {
		timeout = timeoutOverride
	}
	client, err := history.NewClient(serverURL, timeout)
	if err != nil {
		return err
	}
	raw, err := client.Fetch(ctx, ref.ID)
	if err != nil {
		return err
	}
	dto, err := history.Normalize(raw, ref.ID)
	if err != nil {
		return err
	}
	payload := raw
	kind := "raw"
	if section != "query" {
		kind = section
		stagePageSize, taskPageSize := 50, 100
		switch section {
		case "stages", "splits":
			if pageSize < 1 || pageSize > 100 {
				return errors.New("page-size for stages/splits must be 1..100")
			}
			stagePageSize = pageSize
		case "tasks":
			if pageSize < 1 || pageSize > 200 {
				return errors.New("page-size for tasks must be 1..200")
			}
			taskPageSize = pageSize
		}
		selected, err := dto.Section(section, page, stagePageSize, page, taskPageSize)
		if err != nil {
			return err
		}
		payload, err = history.MarshalCompact(selected)
		if err != nil {
			return fmt.Errorf("encode %s DTO: %w", section, err)
		}
	}
	if writeStdout {
		if _, err := stdout.Write(payload); err != nil {
			return err
		}
		_, err = io.WriteString(stdout, "\n")
		return err
	}
	exportPath, size, err := history.Export(cfg.ExportDir, ref.ID, kind, payload)
	if err != nil {
		return err
	}
	manifest := map[string]any{
		"query_id":    dto.QueryID,
		"query_ref":   dto.QueryRef,
		"state":       dto.Summary.State,
		"kind":        kind,
		"export_path": exportPath,
		"bytes":       size,
		"warnings":    dto.Warnings,
	}
	encoded, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	_, err = stdout.Write(append(encoded, '\n'))
	return err
}

func newConfigCmd(store config.Store, stdout io.Writer) *cobra.Command {
	command := &cobra.Command{Use: "config", Short: "查看或更新本地配置"}
	command.AddCommand(&cobra.Command{
		Use:   "show",
		Short: "显示生效配置",
		Args:  exactArgs(0),
		RunE: func(_ *cobra.Command, _ []string) error {
			cfg, err := store.Load()
			if err != nil {
				return err
			}
			path, err := store.Path()
			if err != nil {
				return err
			}
			return printJSON(stdout, map[string]any{"config_path": path, "server_url": cfg.ServerURL, "export_dir": cfg.ExportDir, "timeout": cfg.Timeout.String()})
		},
	})
	command.AddCommand(&cobra.Command{
		Use:   "set <server_url|export_dir|timeout> <value>",
		Short: "更新单个配置项",
		Args:  exactArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := store.Set(args[0], args[1])
			if err != nil {
				return err
			}
			return printJSON(stdout, map[string]any{"updated": args[0], "server_url": cfg.ServerURL, "export_dir": cfg.ExportDir, "timeout": cfg.Timeout.String()})
		},
	})
	return command
}

func newMCPCmd(store config.Store, stdout io.Writer, serverOverride *string, timeoutOverride *time.Duration) *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "以 MCP stdio 模式启动",
		Args:  exactArgs(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := store.Load()
			if err != nil {
				return err
			}
			if *timeoutOverride > 0 {
				cfg.Timeout = *timeoutOverride
			}
			tool := &mcp.Tool{Config: cfg, Server: *serverOverride}
			return (&mcp.Server{In: cmd.InOrStdin(), Out: stdout, Tool: tool}).Serve(cmd.Context())
		},
	}
}

func newInstallCmd(stdout io.Writer) *cobra.Command {
	var mode, agent string
	var dryRun bool
	command := &cobra.Command{
		Use:   "install",
		Short: "安装 CLI/MCP skill 到 Pi、Codex 或 OpenCode",
		Args:  exactArgs(0),
		RunE: func(_ *cobra.Command, _ []string) error {
			report, err := installer.Install(installer.Options{Mode: mode, Agent: agent, DryRun: dryRun})
			if err != nil {
				return err
			}
			return printJSON(stdout, report)
		},
	}
	command.Flags().StringVar(&mode, "mode", "", "cli 或 mcp")
	command.Flags().StringVar(&agent, "agent", "", "pi、codex 或 opencode")
	command.Flags().BoolVar(&dryRun, "dry-run", false, "只显示计划，不写入文件")
	return command
}

func exactArgs(count int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) != count {
			return fmt.Errorf("%s 需要 %d 个参数，收到 %d 个", cmd.CommandPath(), count, len(args))
		}
		return nil
	}
}

func printJSON(writer io.Writer, value any) error {
	encoder := json.NewEncoder(writer)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(value)
}
