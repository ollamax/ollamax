// Package errtypes contains custom error types
package errtypes

import (
	"fmt"
	"strings"
)

const (
	UnknownOllamaxKeyErrMsg = "unknown ollamax key"
	InvalidModelNameErrMsg  = "invalid model name"
)

// TODO: This should have a structured response from the API
type UnknownOllamaxKey struct {
	Key string
}

func (e *UnknownOllamaxKey) Error() string {
	return fmt.Sprintf("unauthorized: %s %q", UnknownOllamaxKeyErrMsg, strings.TrimSpace(e.Key))
}
