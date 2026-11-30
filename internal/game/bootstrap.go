// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/playbymail/sjantolin/internal/cerrs"
	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
	"golang.org/x/crypto/bcrypt"
)

// BootstrapOptions configures world bootstrapping.
type BootstrapOptions struct {
	MapName       string // embedded map name; defaults to "shintolin.tsv"
	Tiles         []data.MapTile
	AdminName     string // required; registration rules (4-20 letters, digits, underscores)
	AdminEmail    string // required; the admin logs in with this address
	AdminPassword string // required; at most MaxPasswordLength bytes
	AdminX        int
	AdminY        int
	Now           time.Time

	// BcryptCost is the cost for hashing AdminPassword.
	// Zero uses bcrypt.DefaultCost; tests and scripts may set bcrypt.MinCost.
	BcryptCost int
}

// Sentinel errors returned by Bootstrap for a missing or invalid admin account.
const (
	ErrBootstrapNameRequired     = cerrs.Error("bootstrap: admin name is required")
	ErrBootstrapInvalidName      = cerrs.Error("bootstrap: admin name must be 4-20 letters, digits, or underscores")
	ErrBootstrapInvalidEmail     = cerrs.Error("bootstrap: admin email is missing or invalid")
	ErrBootstrapPasswordRequired = cerrs.Error("bootstrap: admin password is required")
	ErrBootstrapPasswordTooLong  = cerrs.Error("bootstrap: admin password is too long")
)

// MaxPasswordLength is the longest password, in bytes, that the login and
// registration forms accept.
const MaxPasswordLength = 64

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

	// The admin account has no defaults: a well-known name and password on a
	// developer account would hand the server to anyone who guessed them.
	switch name := opts.AdminName; {
	case name == "":
		return res, ErrBootstrapNameRequired
	case len(name) < 4 || len(name) > 20 || !validUsernameRe.MatchString(name):
		return res, ErrBootstrapInvalidName
	}
	opts.AdminEmail = strings.TrimSpace(opts.AdminEmail)
	if !validEmailRe.MatchString(opts.AdminEmail) {
		return res, ErrBootstrapInvalidEmail
	}
	switch {
	case opts.AdminPassword == "":
		return res, ErrBootstrapPasswordRequired
	case len(opts.AdminPassword) > MaxPasswordLength:
		return res, ErrBootstrapPasswordTooLong
	}
	cost := opts.BcryptCost
	if cost == 0 {
		cost = bcrypt.DefaultCost
	}
	if opts.Now.IsZero() {
		opts.Now = time.Now().UTC()
	}

	if err := st.InitSchema(ctx); err != nil {
		return res, err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(opts.AdminPassword), cost)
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
