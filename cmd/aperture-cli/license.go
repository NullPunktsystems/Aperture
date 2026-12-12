package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

const defaultLicenseRefreshAPI = "https://api-sandbox.nullpunkt.xenoo.dev"

// extractGlobalLicenseFlag extracts --license <path> or --license=<path> from
// raw CLI arguments so the flag works before or after any subcommand.
func extractGlobalLicenseFlag(raw []string) (string, []string) {
	var licPath string
	rest := make([]string, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		arg := raw[i]
		if arg == "--license" || arg == "-license" {
			if i+1 < len(raw) {
				licPath = raw[i+1]
				i++
			}
			continue
		}
		if strings.HasPrefix(arg, "--license=") {
			licPath = strings.TrimPrefix(arg, "--license=")
			continue
		}
		if strings.HasPrefix(arg, "-license=") {
			licPath = strings.TrimPrefix(arg, "-license=")
			continue
		}
		rest = append(rest, arg)
	}
	return strings.TrimSpace(licPath), rest
}

func runLicenseCLI(ctx context.Context, args []string) {
	sub := "status"
	subArgs := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = strings.ToLower(strings.TrimSpace(args[0]))
		subArgs = args[1:]
	}

	switch sub {
	case "status":
		fs := flag.NewFlagSet("license status", flag.ExitOnError)
		human := fs.Bool("human", false, "Print concise human-readable license status")
		_ = fs.Parse(subArgs)

		st := evalgate.Active()
		if *human {
			mode := "EVALUATION"
			if st.Valid && st.Unlocked {
				mode = "LICENSED"
			}
			tier := "evaluation"
			if st.Payload != nil && st.Payload.Tier != "" {
				tier = st.Payload.Tier
			}
			fmt.Printf("LICENSE %s (%s) · tier=%s · watermark=%v · source=%s\n",
				mode, st.Code, tier, st.RequiresWatermark(), st.Source)
			return
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(st); err != nil {
			fatalf("encode license status: %v", err)
		}

	case "refresh":
		fs := flag.NewFlagSet("license refresh", flag.ExitOnError)
		token := fs.String("token", "", "Nullpunkt refresh token (e.g. NP-PRO-...)")
		apiURL := fs.String("api", defaultLicenseRefreshAPI, "Nullpunkt license refresh API base URL")
		outPath := fs.String("out", evalgate.LicenseFlagPath(), "Destination .nplic file path (default ~/.config/nullpunkt/license.nplic)")
		_ = fs.Parse(subArgs)

		if strings.TrimSpace(*token) == "" {
			fatalf("license refresh: --token NP-PRO-... is required")
		}
		reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()

		res, err := license.RefreshFromAPI(reqCtx, nil, *apiURL, *token, *outPath, license.VerifyOptions{})
		if err != nil {
			fatalf("license refresh: %v", err)
		}
		evalgate.SetStatus(res.Status)

		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(res); err != nil {
			fatalf("encode license refresh result: %v", err)
		}

	default:
		fatalf("license: unknown subcommand %q (expected status|refresh)", sub)
	}
}
