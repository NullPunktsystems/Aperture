package main

import (
	"context"
	"os"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

const defaultLicenseRefreshAPI = license.DefaultRefreshAPIURL

// extractGlobalLicenseFlag extracts --license <path> or --license=<path> from
// raw CLI arguments so the flag works before or after any subcommand.
func extractGlobalLicenseFlag(raw []string) (string, []string) {
	return license.ExtractGlobalLicenseFlag(raw)
}

func runLicenseCLI(ctx context.Context, args []string) {
	if code := license.RunLicenseCLI(ctx, evalgate.Gate(), args, license.CLIConfig{
		AppName:       "aperture-cli",
		DefaultAPIURL: defaultLicenseRefreshAPI,
	}, os.Stdout, os.Stderr); code != 0 {
		os.Exit(code)
	}
}
