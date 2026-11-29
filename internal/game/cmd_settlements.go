// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"errors"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

const (
	// SettleTotemExclusionRadius is the minimum distance from any existing totem.
	SettleTotemExclusionRadius = 10
	// SettleHutRadius is the search radius for required huts.
	SettleHutRadius = 2
	// SettleMinimumHuts is the minimum number of huts required to found a settlement.
	SettleMinimumHuts = 3
	// SettleClaimRadius is the radius of tiles claimed by a newly founded settlement.
	SettleClaimRadius = 5
)

var settlementNameRe = regexp.MustCompile(`^[A-Za-z0-9_]+(\s[A-Za-z0-9_]+)*$`)

// TotemDistance pairs an existing totem tile with its Euclidean distance from center.
type TotemDistance struct {
	Tile     *store.Tile
	Distance float64
}

// SettleView holds the read-only state needed to render GET /game/settle.
//
// Coffee: apps/game/routes/settle.coffee
type SettleView struct {
	Character           *store.Character
	CharacterSettlement *store.Settlement
	TotemCount          int
	NearestTotemDist    int
	HutCount            int
	SettlementRadius    int
	HutRadius           int
	MinimumHuts         int
	CanSettle           bool
}

// TilesInCircleAround returns all stored tiles on floor z within Euclidean radius of (cx, cy).
//
// Coffee: queries/tiles_in_circle_around.coffee
func TilesInCircleAround(tx *store.Tx, cx, cy, z, radius int) ([]*store.Tile, error) {
	tiles, err := tx.TilesInRect(cx-radius, cx+radius, cy-radius, cy+radius, z)
	if err != nil {
		return nil, err
	}
	r2 := radius * radius
	var out []*store.Tile
	for _, t := range tiles {
		dx := t.X - cx
		dy := t.Y - cy
		if dx*dx+dy*dy <= r2 {
			out = append(out, t)
		}
	}
	return out, nil
}

// BuildingsInRadius returns the number of exterior tiles within radius of (cx, cy)
// that currently hold buildingID.
//
// Coffee: queries/buildings_in_radius.coffee
func BuildingsInRadius(tx *store.Tx, cx, cy, radius int, buildingID string) (int, error) {
	tiles, err := TilesInCircleAround(tx, cx, cy, 0, radius)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, t := range tiles {
		if t.Building == buildingID {
			count++
		}
	}
	return count, nil
}

// DistanceToClosestTotems returns all totem tiles within radius of (cx, cy),
// sorted closest first by Euclidean distance.
//
// Coffee: queries/distance_to_closest_totem.coffee
func DistanceToClosestTotems(tx *store.Tx, cx, cy, radius int) ([]TotemDistance, error) {
	tiles, err := TilesInCircleAround(tx, cx, cy, 0, radius)
	if err != nil {
		return nil, err
	}
	var out []TotemDistance
	for _, t := range tiles {
		if t.Building == "totem" {
			dist := math.Hypot(float64(t.X-cx), float64(t.Y-cy))
			out = append(out, TotemDistance{Tile: t, Distance: dist})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Distance < out[j].Distance
	})
	return out, nil
}

// LoadSettleView loads the settlement-founding eligibility check for charID's current tile.
//
// Coffee: apps/game/routes/settle.coffee
func LoadSettleView(tx *store.Tx, charID int) (*SettleView, error) {
	char, err := tx.CharacterByID(charID)
	if err != nil {
		return nil, err
	}
	var settlement *store.Settlement
	if char.SettlementID != 0 {
		s, err := tx.SettlementByID(char.SettlementID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		settlement = s
	}
	totems, err := DistanceToClosestTotems(tx, char.X, char.Y, SettleTotemExclusionRadius)
	if err != nil {
		return nil, err
	}
	huts, err := BuildingsInRadius(tx, char.X, char.Y, SettleHutRadius, "hut")
	if err != nil {
		return nil, err
	}
	nearest := 0
	if len(totems) > 0 {
		nearest = int(math.Floor(totems[0].Distance))
	}
	return &SettleView{
		Character:           char,
		CharacterSettlement: settlement,
		TotemCount:          len(totems),
		NearestTotemDist:    nearest,
		HutCount:            huts,
		SettlementRadius:    SettleTotemExclusionRadius,
		HutRadius:           SettleHutRadius,
		MinimumHuts:         SettleMinimumHuts,
		CanSettle:           len(totems) == 0 && huts >= SettleMinimumHuts,
	}, nil
}

// FoundSettlement validates settlement-founding rules, charges the totem recipe,
// builds the HQ totem, creates the settlement, claims radius-5 tiles, and broadcasts
// the founding announcement.
//
// Coffee: apps/game/routes/settle.coffee
// Coffee: commands/create_settlement.coffee
func FoundSettlement(tx *store.Tx, d *data.Data, now time.Time, rng *Rand, charID int, rawName string) (*store.Settlement, error) {
	now = now.UTC()
	char, err := tx.CharacterByID(charID)
	if err != nil {
		return nil, err
	}
	if char.HP < 1 {
		return nil, userError("You cannot do that while dazed.")
	}
	name := strings.TrimSpace(rawName)
	if name == "" {
		return nil, userError("You must provide a name for your new settlement.")
	}
	if len(name) < 2 {
		return nil, userError("Settlement name not long enough.")
	}
	if len(name) > 32 {
		return nil, userError("Settlement name too long.")
	}
	if char.SettlementID != 0 {
		return nil, userError("You must leave your current settlement before starting a new one.")
	}
	if char.Z != 0 {
		return nil, userError("You cannot build a building inside a building.")
	}

	tile, err := loadTileOrSynthetic(tx, char.X, char.Y, 0)
	if err != nil {
		return nil, err
	}
	if tile.Region == "" {
		return nil, userError("Cannot create settlements in the wilderness.")
	}

	totems, err := BuildingsInRadius(tx, tile.X, tile.Y, SettleTotemExclusionRadius, "totem")
	if err != nil {
		return nil, err
	}
	if totems > 0 {
		return nil, userError("There are settlements too close.")
	}
	huts, err := BuildingsInRadius(tx, tile.X, tile.Y, SettleHutRadius, "hut")
	if err != nil {
		return nil, err
	}
	if huts < SettleMinimumHuts {
		return nil, userError("There are not enough huts nearby.")
	}
	if tile.Building != "" {
		return nil, userError("There is already a building here.")
	}
	if !settlementNameRe.MatchString(name) {
		return nil, userError("Invalid settlement name.")
	}

	totem := d.Buildings["totem"]
	if totem == nil || totem.Build == nil {
		return nil, userError("Invalid Building")
	}
	tr := d.Terrains[tile.Terrain]
	if tr == nil || len(tr.Buildable) == 0 {
		return nil, userError("Nothing can be built here.")
	}
	if !tr.CanBuildSize(totem.Size) {
		return nil, userError("You cannot build that here.")
	}

	// Check name uniqueness before taking items/AP.
	allSettlements, err := tx.AllSettlements()
	if err != nil {
		return nil, err
	}
	slug := Slugify(name)
	for _, s := range allSettlements {
		if strings.EqualFold(s.Name, name) || s.Slug == slug {
			return nil, userError("Settlement name already in use.")
		}
	}

	// Validate and deduct totem build costs (skill, AP, items, tools).
	if _, err := Take(tx, d, now, rng, char, tile, takeSpecFromRecipe(totem.Build.Takes)); err != nil {
		return nil, err
	}

	// Place HQ totem on tile.
	if err := CreateBuilding(tx, tile, totem, true); err != nil {
		return nil, err
	}

	// Insert settlement row + founder membership + update founder record.
	sid, err := tx.CreateSettlement(store.NewSettlement{
		Slug:      slug,
		Name:      name,
		X:         tile.X,
		Y:         tile.Y,
		Region:    tile.Region,
		Radius:    SettleClaimRadius,
		FounderID: char.ID,
		Now:       now,
	})
	if err != nil {
		if errors.Is(err, store.ErrNameTaken) {
			return nil, userError("Settlement name already in use.")
		}
		return nil, err
	}
	settlement, err := tx.SettlementByID(sid)
	if err != nil {
		return nil, err
	}

	// Claim all exterior tiles (creating default tiles if absent) and existing interior tiles within radius 5.
	coords := CoordsInCircleAround(Coord{X: tile.X, Y: tile.Y}, SettleClaimRadius)
	for _, c := range coords {
		if _, err := tx.EnsureTile(c.X, c.Y, 0, data.DefaultTerrain); err != nil {
			return nil, err
		}
		if err := tx.SetTileSettlement(c.X, c.Y, 0, settlement.ID); err != nil {
			return nil, err
		}
		if _, err := tx.TileAt(c.X, c.Y, 1); err == nil {
			if err := tx.SetTileSettlement(c.X, c.Y, 1, settlement.ID); err != nil {
				return nil, err
			}
		} else if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}

	payload := MessagePayload{
		SettlementID: settlement.ID,
		Name:         settlement.Name,
		Slug:         settlement.Slug,
	}
	if err := SendMessage(tx, rng, now, "settled", char, char.ID, "", "", payload); err != nil {
		return nil, err
	}
	if err := BroadcastMessage(tx, rng, now, "settled_nearby", char, []int{char.ID}, "", "", payload); err != nil {
		return nil, err
	}
	return settlement, nil
}

// JoinSettlement adds char to settlement (non-provisional and leader if population==0,
// otherwise provisional) and sends join/join_nearby notifications.
//
// Coffee: commands/join_settlement.coffee
func JoinSettlement(tx *store.Tx, now time.Time, rng *Rand, char *store.Character, settlement *store.Settlement) error {
	if settlement == nil {
		return userError("Invalid Settlement")
	}
	if settlement.Destroyed != nil {
		return userError("That settlement has been destroyed.")
	}
	now = now.UTC()

	members, err := tx.SettlementMembers(settlement.ID)
	if err != nil {
		return err
	}
	isFirst := len(members) == 0
	provisional := !isFirst

	if err := tx.JoinSettlement(settlement.ID, char.ID, provisional, now); err != nil {
		return err
	}
	if isFirst {
		if err := tx.SetSettlementLeader(settlement.ID, char.ID); err != nil {
			return err
		}
	}
	char.SettlementID = settlement.ID
	char.SettlementProvisional = provisional

	if err := SendMessage(tx, rng, now, "join", char, char.ID, "", "", MessagePayload{
		SettlementID:   settlement.ID,
		SettlementName: settlement.Name,
		SettlementSlug: settlement.Slug,
		Leader:         isFirst,
	}); err != nil {
		return err
	}
	return SendMessageSettlement(tx, rng, now, "join_nearby", char, settlement.ID, []int{char.ID}, "", "", MessagePayload{})
}
