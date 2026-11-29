// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package data

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"
)

//go:embed release-notes/*/*.md
var embeddedReleaseNotes embed.FS

//go:embed sotg/2015-07-17.md
var sotg20150717 string

// ReleaseNote is a single dated release note loaded from embedded Markdown.
// Coffee: apps/website/routes/home.coffee
type ReleaseNote struct {
	Date     time.Time
	Markdown string
}

// LoadReleaseNotes returns all embedded release notes sorted newest first.
// Coffee: apps/website/routes/home.coffee
func LoadReleaseNotes() ([]ReleaseNote, error) {
	var notes []ReleaseNote
	err := fs.WalkDir(embeddedReleaseNotes, "release-notes", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
			return err
		}
		base := strings.TrimSuffix(path.Base(p), ".md")
		date, err := time.Parse("2006-01-02", base)
		if err != nil {
			return fmt.Errorf("release note %q: parse date: %w", p, err)
		}
		raw, err := embeddedReleaseNotes.ReadFile(p)
		if err != nil {
			return fmt.Errorf("release note %q: %w", p, err)
		}
		notes = append(notes, ReleaseNote{
			Date:     date.UTC(),
			Markdown: string(raw),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(notes, func(a, b ReleaseNote) int {
		if a.Date.After(b.Date) {
			return -1
		}
		if a.Date.Before(b.Date) {
			return 1
		}
		return 0
	})
	return notes, nil
}

// SotG20150717 returns the embedded State of the Game post from 2015-07-17.
// Coffee: apps/website/routes/content.coffee
func SotG20150717() string {
	return sotg20150717
}
