//go:build darwin

package ui

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func launchCLITerminal(exe string, args []string) error {
	parts := []string{shellSingleQuote(exe)}
	for _, a := range args {
		parts = append(parts, shellSingleQuote(a))
	}
	script := strings.Join(parts, " ") + "; echo; read -p 'Press Enter to close...' _"
	oscript := `tell application "Terminal" to do script ` + appleQuote(script)
	c := exec.Command("osascript", "-e", oscript)
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("osascript: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func appleQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
