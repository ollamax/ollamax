// Command ollamax-market generates and verifies Ollamax plugin marketplace
// indexes. It never installs or executes plugin code.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/ollamax/ollamax/pluginmarket"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "generate":
		err = runGenerate(os.Args[2:])
	case "verify":
		err = runVerify(os.Args[2:])
	case "pack":
		err = runPack(os.Args[2:])
	case "-h", "--help", "help":
		usage()
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ollamax-market:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `Usage:
  ollamax-market generate --spec sources.json --output index.json
  ollamax-market verify <index.json>
  ollamax-market pack --dir <plugin dir> --out <plugin.7z>`)
}

func runPack(args []string) error {
	fs := flag.NewFlagSet("pack", flag.ContinueOnError)
	dir := fs.String("dir", "", "plugin directory to pack (must contain ollamax.plugin.json)")
	out := fs.String("out", "", "output .7z path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dir == "" || *out == "" {
		return fmt.Errorf("--dir and --out are required")
	}
	sha, err := pluginmarket.PackSevenZip(*dir, *out)
	if err != nil {
		return err
	}
	fmt.Printf("packed %s\nsha256: %s\n", *out, sha)
	return nil
}

func runGenerate(args []string) error {
	fs := flag.NewFlagSet("generate", flag.ContinueOnError)
	specPath := fs.String("spec", "", "sources spec JSON file (required)")
	outPath := fs.String("output", "", "output index.json path (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *specPath == "" || *outPath == "" {
		return fmt.Errorf("--spec and --output are required")
	}
	data, err := os.ReadFile(*specPath)
	if err != nil {
		return err
	}
	var spec pluginmarket.BuildSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		return fmt.Errorf("parse spec: %w", err)
	}
	idx, err := pluginmarket.BuildIndex(spec, time.Now().Unix())
	if err != nil {
		return err
	}
	out, err := pluginmarket.WriteIndex(idx)
	if err != nil {
		return err
	}
	if err := os.WriteFile(*outPath, out, 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s (%d plugins)\n", *outPath, len(idx.Plugins))
	return nil
}

func runVerify(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("verify expects exactly one index.json path")
	}
	data, err := os.ReadFile(args[0])
	if err != nil {
		return err
	}
	// Use the file path only for local relative-icon resolution: local files may
	// omit an https base, so pass "" when validating local files.
	idx, err := pluginmarket.ParseIndex(data, "")
	if err != nil {
		return err
	}
	for _, p := range idx.Plugins {
		fmt.Printf("%s (%d versions) — latest %s\n", p.Name, len(p.Versions), p.Versions[0].Version)
	}
	return nil
}
