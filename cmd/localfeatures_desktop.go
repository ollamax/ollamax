//go:build windows || darwin

package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	appserver "github.com/ollamax/ollamax/app/server"
	"github.com/ollamax/ollamax/app/store"
	"github.com/ollamax/ollamax/localfeatures"
)

func newDesktopFeaturesCommands() []*cobra.Command {
	return []*cobra.Command{newDesktopConfigCommand(), newDesktopChatsRoot()}
}

func newDesktopConfigCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   "config",
		Short: "Desktop settings, runtime tuning, directories and cloud toggle (same store as GUI Settings)",
	}

	var showJSON bool
	show := &cobra.Command{
		Use:   "show",
		Short: "Show current desktop settings and effective directories",
		RunE: func(cmd *cobra.Command, args []string) error {
			st := &store.Store{}
			defer st.Close()
			s, err := st.Settings()
			if err != nil {
				return err
			}
			cloudDisabled, cloudSource, _ := st.CloudStatus()
			payload := map[string]any{
				"settings":      s,
				"paths":         localfeatures.BuildPathsView(s.Models),
				"cloudDisabled": cloudDisabled,
				"cloudSource":   cloudSource,
			}
			return printJSONOr(cmd, showJSON, payload, func() {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				_ = enc.Encode(payload)
			})
		},
	}
	show.Flags().BoolVar(&showJSON, "json", false, "Output JSON")

	var setModels string
	var setCtx int
	set := &cobra.Command{
		Use:   "set",
		Short: "Update desktop settings flags (only explicitly passed flags are changed; restart inference to apply serve flags)",
		RunE: func(cmd *cobra.Command, args []string) error {
			st := &store.Store{}
			defer st.Close()
			s, err := st.Settings()
			if err != nil {
				return err
			}
			changed := false
			if cmd.Flags().Changed("models") {
				s.Models = setModels
				changed = true
			}
			if cmd.Flags().Changed("context-length") {
				s.ContextLength = setCtx
				changed = true
			}
			setBool := func(flag string, dst *bool) {
				if cmd.Flags().Changed(flag) {
					v, _ := cmd.Flags().GetBool(flag)
					*dst = v
					changed = true
				}
			}
			setBool("expose", &s.Expose)
			setBool("browser", &s.Browser)
			setBool("survey", &s.Survey)
			setBool("tools", &s.Tools)
			setBool("agent", &s.Agent)
			setBool("think", &s.ThinkEnabled)
			setBool("websearch", &s.WebSearchEnabled)
			setBool("auto-update", &s.AutoUpdateEnabled)
			if changed {
				if err := st.SetSettings(s); err != nil {
					return err
				}
			}
			if cmd.Flags().Changed("cloud") {
				en, _ := cmd.Flags().GetBool("cloud")
				if err := st.SetCloudEnabled(en); err != nil {
					return err
				}
				changed = true
			}
			if !changed {
				fmt.Fprintln(cmd.OutOrStdout(), "未指定要修改的参数；使用 --help 查看可设置项。")
				return nil
			}
			fmt.Fprintln(cmd.OutOrStdout(), "设置已保存（与桌面 GUI 共用同一数据库；OLLAMAX_MODELS/上下文/监听等模型服务参数在下次重启推理服务时生效）。")
			return nil
		},
	}
	set.Flags().StringVar(&setModels, "models", "", "Models directory (authoritative)")
	set.Flags().IntVar(&setCtx, "context-length", 0, "Context length (e.g. 4096, 8192, 32768)")
	set.Flags().Bool("expose", false, "Allow LAN access (requires API key)")
	set.Flags().Bool("browser", false, "Allow browser origins (CORS)")
	set.Flags().Bool("survey", false, "Allow anonymous usage info sharing")
	set.Flags().Bool("tools", false, "Enable tools")
	set.Flags().Bool("agent", false, "Enable multi-turn agent mode")
	set.Flags().Bool("think", false, "Enable thinking")
	set.Flags().Bool("websearch", false, "Enable web search")
	set.Flags().Bool("auto-update", false, "Automatically download app updates")
	set.Flags().Bool("cloud", false, "Enable/disable cloud features (opt-in)")

	paths := &cobra.Command{
		Use:   "paths",
		Short: "Show or set HF download and conversion output directories",
		RunE: func(cmd *cobra.Command, args []string) error {
			st := &store.Store{}
			defer st.Close()
			s, _ := st.Settings()
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(localfeatures.BuildPathsView(s.Models))
		},
	}
	var pathsHF, pathsConv string
	pathsSet := &cobra.Command{
		Use:   "set",
		Short: "Set custom directories (--hf-dir / --convert-dir; pass empty string \"\" to reset default)",
		RunE: func(cmd *cobra.Command, args []string) error {
			var hfPtr, convPtr *string
			if cmd.Flags().Changed("hf-dir") {
				hfPtr = &pathsHF
			}
			if cmd.Flags().Changed("convert-dir") {
				convPtr = &pathsConv
			}
			if hfPtr == nil && convPtr == nil {
				return errors.New("请至少指定 --hf-dir 或 --convert-dir")
			}
			if _, err := localfeatures.UpdatePathSettings(hfPtr, convPtr); err != nil {
				return err
			}
			return paths.RunE(cmd, args)
		},
	}
	pathsSet.Flags().StringVar(&pathsHF, "hf-dir", "", "HF downloads root directory")
	pathsSet.Flags().StringVar(&pathsConv, "convert-dir", "", "GGUF conversion output directory")
	paths.AddCommand(pathsSet)

	var runtimeJSON string
	runtimeGet := &cobra.Command{
		Use:   "runtime",
		Short: "Show runtime tuning config (listenHost, port, API key, parallel, keepAlive, ...)",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, saved, err := appserver.LoadRuntimeConfig()
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(map[string]any{"saved": saved, "config": cfg})
		},
	}
	runtimeSet := &cobra.Command{
		Use:   "set",
		Short: "Update runtime tuning via JSON patch (non-loopback listen auto-enables API key)",
		Example: `  ollamax config set --listen-host 0.0.0.0 --port 11434 --api-auth true
  ollamax config runtime set --json '{"numParallel":2,"keepAlive":"10m"}'`,
		RunE: func(cmd *cobra.Command, args []string) error {
			patch := map[string]json.RawMessage{}
			if runtimeJSON != "" {
				if err := json.Unmarshal([]byte(runtimeJSON), &patch); err != nil {
					return fmt.Errorf("--json 解析失败: %w", err)
				}
			}
			put := func(flag, key string, isInt, isBool bool) {
				if !cmd.Flags().Changed(flag) {
					return
				}
				if isInt {
					v, _ := cmd.Flags().GetInt(flag)
					patch[key] = json.RawMessage(strconv.Itoa(v))
				} else if isBool {
					v, _ := cmd.Flags().GetBool(flag)
					patch[key] = json.RawMessage(strconv.FormatBool(v))
				} else {
					v, _ := cmd.Flags().GetString(flag)
					b, _ := json.Marshal(v)
					patch[key] = b
				}
			}
			put("listen-host", "listenHost", false, false)
			put("port", "port", true, false)
			put("api-auth", "apiAuthEnabled", false, true)
			put("api-key", "apiKey", false, false)
			put("origins", "origins", false, false)
			put("num-parallel", "numParallel", true, false)
			put("keep-alive", "keepAlive", false, false)
			cfg, err := appserver.MergeRuntimeConfig(patch)
			if err != nil {
				return err
			}
			if err := appserver.SaveRuntimeConfig(cfg); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "运行时配置已保存（重启推理服务生效）。")
			return nil
		},
	}
	runtimeSet.Flags().StringVar(&runtimeJSON, "json", "", "JSON patch")
	runtimeSet.Flags().String("listen-host", "", "Listen host (127.0.0.1 or 0.0.0.0)")
	runtimeSet.Flags().Int("port", 0, "Port")
	runtimeSet.Flags().Bool("api-auth", false, "Enable API key auth")
	runtimeSet.Flags().String("api-key", "", "API key (sk- + 24-128 chars)")
	runtimeSet.Flags().String("origins", "", "Extra CORS origins")
	runtimeSet.Flags().Int("num-parallel", 0, "OLLAMAX_NUM_PARALLEL")
	runtimeSet.Flags().String("keep-alive", "", "OLLAMAX_KEEP_ALIVE")

	cloudGet := &cobra.Command{
		Use: "cloud", Short: "Show cloud status",
		RunE: func(cmd *cobra.Command, args []string) error {
			st := &store.Store{}
			defer st.Close()
			disabled, source, err := st.CloudStatus()
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(map[string]any{"cloudDisabled": disabled, "source": source, "cloudEnabled": !disabled})
		},
	}
	var cloudEnabled bool
	cloudSet := &cobra.Command{
		Use: "cloud-set", Short: "Enable or disable cloud features",
		RunE: func(cmd *cobra.Command, args []string) error {
			st := &store.Store{}
			defer st.Close()
			if err := st.SetCloudEnabled(cloudEnabled); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "cloudEnabled = %v\n", cloudEnabled)
			return nil
		},
	}
	cloudSet.Flags().BoolVar(&cloudEnabled, "enabled", false, "true to enable cloud, false to disable")

	root.AddCommand(show, set, paths, runtimeGet, runtimeSet, cloudGet, cloudSet)
	return root
}

func newDesktopChatsCommand() []*cobra.Command {
	return []*cobra.Command{newDesktopChatsRoot()}
}

func newDesktopChatsRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   "chats",
		Short: "Read and manage GUI conversation history (same database as desktop app)",
	}
	list := &cobra.Command{
		Use: "list", Short: "List GUI conversations",
		RunE: func(cmd *cobra.Command, args []string) error {
			st := &store.Store{}
			defer st.Close()
			chats, err := st.Chats()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			for _, c := range chats {
				fmt.Fprintf(out, "%s  %s  (%d messages, %s)\n", c.ID, c.Title, len(c.Messages), c.CreatedAt.Format("2006-01-02 15:04"))
			}
			return nil
		},
	}
	show := &cobra.Command{
		Use: "show CHAT_ID", Short: "Print messages of a conversation",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st := &store.Store{}
			defer st.Close()
			chat, err := st.Chat(args[0])
			if err != nil {
				return err
			}
			if chat == nil {
				return fmt.Errorf("conversation %s not found", args[0])
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "# %s\n\n", chat.Title)
			for _, m := range chat.Messages {
				fmt.Fprintf(out, "[%s] %s\n\n", m.Role, m.Content)
			}
			return nil
		},
	}
	rename := &cobra.Command{
		Use: "rename CHAT_ID TITLE", Short: "Rename a GUI conversation",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			st := &store.Store{}
			defer st.Close()
			chat, err := st.Chat(args[0])
			if err != nil || chat == nil {
				return fmt.Errorf("conversation %s not found", args[0])
			}
			chat.Title = args[1]
			return st.SetChat(*chat)
		},
	}
	var delYes bool
	del := &cobra.Command{
		Use: "delete CHAT_ID", Short: "Delete a GUI conversation",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !delYes {
				return errors.New("删除会话不可撤销，请加 --yes 确认")
			}
			st := &store.Store{}
			defer st.Close()
			return st.DeleteChat(args[0])
		},
	}
	del.Flags().BoolVar(&delYes, "yes", false, "Confirm deletion")
	root.AddCommand(list, show, rename, deleteAliasCheck(del))
	return root
}

func deleteAliasCheck(c *cobra.Command) *cobra.Command { return c }
