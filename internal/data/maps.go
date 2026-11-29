// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package data

import (
	"embed"
	"fmt"
	"strconv"
	"strings"
)

//go:embed maps/*.tsv
var embeddedMaps embed.FS

// LoadMap parses one of the embedded TSV map backups ("bootstrap.tsv" or "shintolin.tsv").
// Coffee: bin/dev/bootstrap
// Coffee: bin/dev/bootstrap-production
func LoadMap(name string) ([]MapTile, error) {
	raw, err := embeddedMaps.ReadFile("maps/" + name)
	if err != nil {
		return nil, fmt.Errorf("load map %q: %w", name, err)
	}
	return ParseMapTSV(string(raw))
}

// ParseMapTSV parses a tab-separated map file with header "X\tY\tRegion\tTerrain".
func ParseMapTSV(content string) ([]MapTile, error) {
	lines := strings.Split(content, "\n")
	if len(lines) == 0 {
		return nil, nil
	}
	var tiles []MapTile
	for i, line := range lines[1:] {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 4 {
			return nil, fmt.Errorf("map line %d: expected 4 columns, got %d", i+2, len(cols))
		}
		x, err := strconv.Atoi(strings.TrimSpace(cols[0]))
		if err != nil {
			return nil, fmt.Errorf("map line %d: bad x %q: %w", i+2, cols[0], err)
		}
		y, err := strconv.Atoi(strings.TrimSpace(cols[1]))
		if err != nil {
			return nil, fmt.Errorf("map line %d: bad y %q: %w", i+2, cols[1], err)
		}
		region := strings.TrimSpace(cols[2])
		if region == "no-region" {
			region = ""
		}
		terrain := strings.TrimSpace(cols[3])
		tiles = append(tiles, MapTile{
			X:       x,
			Y:       y,
			Region:  region,
			Terrain: terrain,
		})
	}
	return tiles, nil
}
