//go:build !windows

package cmd

import (
	"os/exec"
	"syscall"
)

func detachServeCmd(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
