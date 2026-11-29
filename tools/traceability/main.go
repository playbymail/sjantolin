// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

// Command traceability checks that every CoffeeScript source file in the
// tracked directories (commands/, queries/, data/actions/, apps/*/routes/, and
// bin/tick_*) is either referenced by a "// Coffee: ..." doc comment in Go
// code or explicitly listed in a waivers file.
//
// Usage:
//
//	go run ./tools/traceability [-root .] [-waived tools/traceability/waived.txt] [-json]
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Report holds the structured result of a traceability audit.
type Report struct {
	Root            string              `json:"root"`
	TotalSources    int                 `json:"total_sources"`
	Ported          map[string][]string `json:"ported"`
	Waived          map[string]string   `json:"waived"`
	Missing         []string            `json:"missing"`
	UnmatchedWaived []string            `json:"unmatched_waived,omitempty"`
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "traceability:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("traceability", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "repository root directory")
	waivedPath := fs.String("waived", "tools/traceability/waived.txt", "path to waived.txt file (relative to -root unless absolute)")
	asJSON := fs.Bool("json", false, "output report as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}

	waivedFile := *waivedPath
	if waivedFile != "" && !filepath.IsAbs(waivedFile) {
		waivedFile = filepath.Join(*root, waivedFile)
	}

	rep, err := Audit(*root, waivedFile)
	if err != nil {
		return err
	}

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(stdout, "traceability audit (%s): %d sources, %d ported, %d waived, %d missing\n",
			rep.Root, rep.TotalSources, len(rep.Ported), len(rep.Waived), len(rep.Missing))
		if len(rep.Missing) > 0 {
			fmt.Fprintln(stdout, "\nmissing:")
			for _, m := range rep.Missing {
				fmt.Fprintf(stdout, "  %s\n", m)
			}
		}
		if len(rep.UnmatchedWaived) > 0 {
			fmt.Fprintln(stdout, "\nunmatched waivers:")
			for _, u := range rep.UnmatchedWaived {
				fmt.Fprintf(stdout, "  %s\n", u)
			}
		}
	}

	if len(rep.Missing) > 0 {
		return fmt.Errorf("%d CoffeeScript source file(s) not ported or waived", len(rep.Missing))
	}
	return nil
}

// Audit walks the tracked CoffeeScript directories and Go source files under
// root and returns a Report of ported, waived, and missing files.
func Audit(root, waivedFile string) (*Report, error) {
	sources, err := discoverCoffeeSources(root)
	if err != nil {
		return nil, err
	}
	refs, err := scanGoCoffeeComments(root)
	if err != nil {
		return nil, err
	}
	waivers, err := loadWaivers(waivedFile)
	if err != nil {
		return nil, err
	}

	rep := &Report{
		Root:         root,
		TotalSources: len(sources),
		Ported:       make(map[string][]string),
		Waived:       make(map[string]string),
	}

	sourceSet := make(map[string]bool, len(sources))
	for _, src := range sources {
		sourceSet[src] = true
		locs := matchRefs(src, refs)
		if len(locs) > 0 {
			rep.Ported[src] = locs
			continue
		}
		if reason, ok := waivers[src]; ok {
			rep.Waived[src] = reason
			continue
		}
		rep.Missing = append(rep.Missing, src)
	}
	slices.Sort(rep.Missing)

	for w := range waivers {
		if !sourceSet[w] {
			rep.UnmatchedWaived = append(rep.UnmatchedWaived, w)
		}
	}
	slices.Sort(rep.UnmatchedWaived)

	return rep, nil
}

// discoverCoffeeSources lists all files in commands/, queries/, data/actions/,
// apps/*/routes/, and bin/tick_* relative to root using forward slashes.
func discoverCoffeeSources(root string) ([]string, error) {
	var dirs []string
	for _, fixed := range []string{"commands", "queries", filepath.Join("data", "actions")} {
		p := filepath.Join(root, fixed)
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			dirs = append(dirs, p)
		}
	}

	routeMatches, err := filepath.Glob(filepath.Join(root, "apps", "*", "routes"))
	if err != nil {
		return nil, err
	}
	for _, m := range routeMatches {
		if info, err := os.Stat(m); err == nil && info.IsDir() {
			dirs = append(dirs, m)
		}
	}

	tickMatches, err := filepath.Glob(filepath.Join(root, "bin", "tick_*"))
	if err != nil {
		return nil, err
	}
	for _, m := range tickMatches {
		if info, err := os.Stat(m); err == nil && info.IsDir() {
			dirs = append(dirs, m)
		}
	}

	seen := make(map[string]bool)
	var out []string
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			if strings.HasPrefix(d.Name(), ".") {
				return nil
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if !seen[rel] {
				seen[rel] = true
				out = append(out, rel)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.Sort(out)
	return out, nil
}

// scanGoCoffeeComments scans Go files under cmd/ and internal/ for
// "// Coffee: <path1>, <path2>" comments and returns a map of pattern -> file:line locations.
func scanGoCoffeeComments(root string) (map[string][]string, error) {
	refs := make(map[string][]string)
	for _, sub := range []string{"cmd", "internal"} {
		dir := filepath.Join(root, sub)
		if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
			continue
		}
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			return parseGoFile(p, rel, refs)
		})
		if err != nil {
			return nil, err
		}
	}
	for k := range refs {
		slices.Sort(refs[k])
		refs[k] = slices.Compact(refs[k])
	}
	return refs, nil
}

func parseGoFile(fullPath, relPath string, refs map[string][]string) error {
	f, err := os.Open(fullPath)
	if err != nil {
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "//") {
			continue
		}
		comment := strings.TrimSpace(strings.TrimPrefix(line, "//"))
		rest, ok := strings.CutPrefix(comment, "Coffee:")
		if !ok {
			continue
		}
		for _, part := range strings.Split(rest, ",") {
			token := strings.TrimSpace(part)
			// Strip optional parenthetical notes after the path.
			if idx := strings.IndexAny(token, " \t("); idx >= 0 {
				token = token[:idx]
			}
			token = strings.TrimRight(token, ".;:")
			if token == "" {
				continue
			}
			loc := fmt.Sprintf("%s:%d", relPath, lineNo)
			refs[token] = append(refs[token], loc)
		}
	}
	return sc.Err()
}

func matchRefs(src string, refs map[string][]string) []string {
	var locs []string
	if exact, ok := refs[src]; ok {
		locs = append(locs, exact...)
	}
	for pattern, patLocs := range refs {
		if !strings.ContainsAny(pattern, "*?[") {
			continue
		}
		if matched, err := path.Match(pattern, src); err == nil && matched {
			locs = append(locs, patLocs...)
		}
	}
	slices.Sort(locs)
	return slices.Compact(locs)
}

func loadWaivers(waivedFile string) (map[string]string, error) {
	waivers := make(map[string]string)
	if waivedFile == "" {
		return waivers, nil
	}
	f, err := os.Open(waivedFile)
	if errors.Is(err, os.ErrNotExist) {
		return waivers, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var pathPart, reason string
		if before, after, ok := strings.Cut(line, "#"); ok {
			pathPart = strings.TrimSpace(before)
			reason = strings.TrimSpace(after)
		} else {
			fields := strings.Fields(line)
			pathPart = fields[0]
			if len(fields) > 1 {
				reason = strings.Join(fields[1:], " ")
			}
		}
		if pathPart != "" {
			waivers[filepath.ToSlash(pathPart)] = reason
		}
	}
	return waivers, sc.Err()
}
