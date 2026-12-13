//go:build !internal_research

package main

import "context"

func handleResearchSubcommand(_ context.Context, _ string, _ []string) bool {
	return false
}

func researchUsageLines() string {
	return ""
}
