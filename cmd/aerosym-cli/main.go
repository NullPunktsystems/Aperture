// Command aerosym-cli is AeroSym's headless batch and CI engineering CLI.
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"

	"github.com/cinderflaer/aerosym/pkg/storage"
)

const version = "0.1.0-phase0"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	sub := os.Args[1]
	args := os.Args[2:]

	var err error
	switch sub {
	case "version", "-v", "--version":
		fmt.Printf("aerosym-cli %s (%s/%s, %s)\n", version, runtime.GOOS, runtime.GOARCH, runtime.Version())
		return
	case "validate":
		err = runValidate(args)
	case "info":
		err = runInfo(args)
	case "help", "-h", "--help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "aerosym-cli: unknown command %q\n", sub)
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Println(`AeroSym Engineering CLI (headless, deterministic SI core)

Usage:
  aerosym-cli <command> [flags] [args]

Commands:
  version                 Print CLI and Go runtime version
  validate <path>         Validate a .aerosym project directory or aircraft JSON file
  info <path>             Display aircraft revision, reference geometry, and component counts`)
}

func runValidate(args []string) error {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: aerosym-cli validate <project-dir-or-aircraft.json>")
	}
	path := fs.Arg(0)
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		manifest, ac, err := storage.LoadProject(path)
		if err != nil {
			return err
		}
		fmt.Printf("OK project=%q schema=%s revision=%s\n", manifest.Name, manifest.Schema, ac.Revision)
		return nil
	}
	ac, err := storage.LoadAircraftFile(path)
	if err != nil {
		return err
	}
	fmt.Printf("OK aircraft=%q schema=%s revision=%s\n", ac.Meta.Name, ac.Schema, ac.Revision)
	return nil
}

func runInfo(args []string) error {
	fs := flag.NewFlagSet("info", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: aerosym-cli info <project-dir-or-aircraft.json>")
	}
	path := fs.Arg(0)
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	var acName, rev, class string
	var sRef, bRef, cRef float64
	var wings, fuses, nacelles, ctrls int

	if fi.IsDir() {
		_, ac, err := storage.LoadProject(path)
		if err != nil {
			return err
		}
		acName, rev, class = ac.Meta.Name, string(ac.Revision), ac.Meta.Classification
		sRef, bRef, cRef = ac.Ref.SRef, ac.Ref.BRef, ac.Ref.CRef
		wings, fuses, nacelles, ctrls = len(ac.Geometry.Wings), len(ac.Geometry.Fuselages), len(ac.Geometry.Nacelles), len(ac.Geometry.Controls)
	} else {
		ac, err := storage.LoadAircraftFile(path)
		if err != nil {
			return err
		}
		acName, rev, class = ac.Meta.Name, string(ac.Revision), ac.Meta.Classification
		sRef, bRef, cRef = ac.Ref.SRef, ac.Ref.BRef, ac.Ref.CRef
		wings, fuses, nacelles, ctrls = len(ac.Geometry.Wings), len(ac.Geometry.Fuselages), len(ac.Geometry.Nacelles), len(ac.Geometry.Controls)
	}

	fmt.Printf("Aircraft:       %s (%s)\n", acName, class)
	fmt.Printf("RevisionID:     %s\n", rev)
	fmt.Printf("Reference Geom: S_ref=%.4f m^2, b_ref=%.4f m, c_ref=%.4f m\n", sRef, bRef, cRef)
	fmt.Printf("Components:     wings=%d fuselages=%d nacelles=%d controls=%d\n", wings, fuses, nacelles, ctrls)
	return nil
}
