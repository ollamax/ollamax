package cmd

import (
	"os/exec"
	"syscall"
)

func detachServeCmd(c *exec.Cmd) {
	// CREATE_NEW_PROCESS_GROUP prevents Ctrl+C from the parent terminal from
	// killing the background serve daemon; CREATE_NO_WINDOW avoids a console pop-up.
	const createNewProcessGroup = 0x00000200
	const createNoWindow = 0x08000000
	c.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNewProcessGroup | createNoWindow,
		HideWindow:    true,
	}
}
