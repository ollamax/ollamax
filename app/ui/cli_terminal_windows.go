//go:build windows

package ui

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const createNewProcessGroup = 0x00000200
const createNewConsole = 0x00000002

func psSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// launchCLITerminal opens Windows Terminal (preferred) or a standalone
// PowerShell console running the exact ollamax executable next to the GUI.
func launchCLITerminal(exe string, args []string) error {
	tokens := []string{"&", psSingleQuote(exe)}
	for _, a := range args {
		tokens = append(tokens, psSingleQuote(a))
	}
	psLine := strings.Join(tokens, " ")

	// Windows Terminal gives tabs, colors and full ConPTY support.
	if wt, err := exec.LookPath("wt.exe"); err == nil && wt != "" {
		c := exec.Command(wt, "new-tab", "--title", "Ollamax CLI", "powershell.exe", "-NoExit", "-Command", psLine)
		c.Dir = filepath.Dir(exe)
		c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewProcessGroup, HideWindow: true}
		if err := c.Start(); err == nil {
			if c.Process != nil {
				_ = c.Process.Release()
			}
			return nil
		}
	}
	// Fallback: a new PowerShell console window.
	c := exec.Command("powershell.exe", "-NoExit", "-Command", psLine)
	c.Dir = filepath.Dir(exe)
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewConsole | createNewProcessGroup}
	if err := c.Start(); err != nil {
		return fmt.Errorf("start powershell: %w", err)
	}
	if c.Process != nil {
		_ = c.Process.Release()
	}
	return nil
}
