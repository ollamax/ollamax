//go:build !(windows || darwin)

package cmd

import (
	"errors"

	"github.com/spf13/cobra"
)

// On Linux the desktop settings SQLite database is not used; GUI-specific
// settings/chat commands report a clear platform note while all other
// cross-platform features (hf, convert, store, engines, plugins, import) work.
func newDesktopFeaturesCommands() []*cobra.Command {
	note := errors.New("该命令操作桌面版（Windows/macOS）设置与会话数据库；当前平台请使用 OLLAMAX_* 环境变量或 ollamax serve 参数")
	cfg := &cobra.Command{Use: "config", Short: "Desktop settings (Windows/macOS only)", RunE: func(*cobra.Command, []string) error { return note }}
	chats := &cobra.Command{Use: "chats", Short: "Desktop conversations (Windows/macOS only)", RunE: func(*cobra.Command, []string) error { return note }}
	return []*cobra.Command{cfg, chats}
}
