package main

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/ollamax/ollamax/cmd"
)

func main() {
	cobra.CheckErr(cmd.NewCLI().ExecuteContext(context.Background()))
}
