// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
	"golang.org/x/crypto/bcrypt"
)

// BootstrapOptions configures world bootstrapping.
type BootstrapOptions struct {
	MapName       string // embedded map name; defaults to "shintolin.tsv"
	Tiles         []data.MapTile
	AdminName     string // defaults to "Ecce"
	AdminEmail    string // defaults to "ecce@example.com"
	AdminPassword string // defaults to "password"
	AdminX        int
	AdminY        int
	Now           time.Time
}

// BootstrapResult summarizes what Bootstrap created.
type BootstrapResult struct {
	TilesLoaded  int
	AdminCreated bool
	AdminID      int
}

// Bootstrap initializes the database schema, loads map tiles into SQLite, and
// ensures an initial developer account exists. It is idempotent: running it
// again updates tiles in place and keeps an existing admin account.
//
// Coffee: bin/dev/bootstrap-production
func Bootstrap(ctx context.Context, st *store.Store, d *data.Data, opts BootstrapOptions) (BootstrapResult, error) {
	var res BootstrapResult

	tiles := opts.Tiles
	if len(tiles) == 0 {
		name := opts.MapName
		if name == "" {
			name = "shintolin.tsv"
		}
		var err error
		tiles, err = data.LoadMap(name)
		if err != nil {
			return res, err
		}
	}

	// Validate every tile before writing anything.
	for i, t := range tiles {
		if _, ok := d.Terrains[t.Terrain]; !ok {
			return res, fmt.Errorf("tile %d (%d,%d): unknown terrain %q", i, t.X, t.Y, t.Terrain)
		}
		if t.Region != "" {
			if _, ok := d.Regions[t.Region]; !ok {
				return res, fmt.Errorf("tile %d (%d,%d): unknown region %q", i, t.X, t.Y, t.Region)
			}
		}
	}

	if opts.AdminName == "" {
		opts.AdminName = "Ecce"
	}
	if opts.AdminEmail == "" {
		opts.AdminEmail = "ecce@example.com"
	}
	if opts.AdminPassword == "" {
		opts.AdminPassword = "password"
	}
	if opts.Now.IsZero() {
		opts.Now = time.Now().UTC()
	}

	if err := st.InitSchema(ctx); err != nil {
		return res, err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(opts.AdminPassword), bcrypt.MinCost)
	if err != nil {
		return res, fmt.Errorf("hash admin password: %w", err)
	}

	err = st.Update(ctx, func(tx *store.Tx) error {
		for _, t := range tiles {
			if err := tx.UpsertTile(t.X, t.Y, 0, t.Terrain, t.Region); err != nil {
				return err
			}
			res.TilesLoaded++
		}

		existing, err := tx.CharacterByName(opts.AdminName)
		if err == nil {
			res.AdminID = existing.ID
			return nil
		}
		if !errors.Is(err, store.ErrNotFound) {
			return err
		}

		id, err := tx.CreateCharacter(store.NewCharacter{
			Slug:         Slugify(opts.AdminName),
			Name:         opts.AdminName,
			Email:        opts.AdminEmail,
			PasswordHash: string(hash),
			X:            opts.AdminX,
			Y:            opts.AdminY,
			Z:            0,
			Now:          opts.Now,
		})
		if err != nil {
			return err
		}
		if err := tx.SetCharacterDeveloper(id, true); err != nil {
			return err
		}
		for _, si := range data.StartingItems {
			if err := tx.AddCharacterItem(id, si.Item, si.Count); err != nil {
				return err
			}
		}
		res.AdminCreated = true
		res.AdminID = id
		return nil
	})
	return res, err
}
