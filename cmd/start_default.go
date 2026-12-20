//go:build !windows && !darwin

package cmd

import (
	"context"
	"errors"

	"github.com/ollamax/ollamax/api"
)

func startApp(ctx context.Context, client *api.Client) error {
	return errors.New("could not connect to ollamax server, run 'ollamax serve' to start it")
}
