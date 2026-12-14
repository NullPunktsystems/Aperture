//go:build !internal_research

package main

import (
	"context"
	"io"
)

func isResearchSubcommand(_ string) bool {
	return false
}

func handleResearchSubcommand(_ context.Context, _ string, _ []string, _, _ io.Writer) (bool, int) {
	return false, 0
}

func researchUsageLines() string {
	return ""
}
