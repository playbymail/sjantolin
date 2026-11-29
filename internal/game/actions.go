// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

const reviveCounterHours = 24

// Option is a single <option value="...">Label</option> entry in an action form.
type Option struct {
	Value string
	Label string
}

// TargetOption identifies a player or creature target in an action dropdown.
type TargetOption struct {
	ID   int
	Name string
}

// ItemOption identifies an item in an action dropdown.
type ItemOption struct {
	ID   string
	Name string
}

// CraftRecipeOption is one craftable/uncraftable recipe entry in the Craft dropdown.
type CraftRecipeOption struct {
	ID        string
	Name      string
	Craftable bool
	AP        int
	Tools     []string
	Items     []store.ItemStack
	Gives     data.RecipeGives
}

// SacrificeOption is one shrine sacrifice button entry.
type SacrificeOption struct {
	ItemID   string
	ItemName string
	Count    int
	Favor    int
}

// ActionCounts tracks how many forms appear on each of the four action tabs.
type ActionCounts struct {
	Location int
	Building int
	Target   int
	Self     int
}

// SimpleAction represents a button-only action with an AP cost.
type SimpleAction struct {
	AP int
}

// AttackBuildingAction holds the weapon choices for attacking the tile's building.
type AttackBuildingAction struct {
	AP      int
	Weapons []Option
}

// AttackPlayerAction holds the targets and weapons for attacking a character or creature.
type AttackPlayerAction struct {
	AP      int
	Targets []Option
	Weapons []Option
}

// BuildAction holds build/upgrade building choices and submit button text.
type BuildAction struct {
	SubmitText string
	Buildings  []Option
}

// CraftAction holds all visible craft recipes.
type CraftAction struct {
	Recipes []CraftRecipeOption
}

// DropAction holds droppable items and max stack count.
type DropAction struct {
	MaxCount   int
	Droppables []Option
}

// FieldSowAction holds plantable seed stacks.
type FieldSowAction struct {
	AP         int
	Plantables []Option
}

// FieldWaterAction holds waterable items.
type FieldWaterAction struct {
	AP         int
	Waterables []ItemOption
}

// FieldHarvestAction holds harvest tools.
type FieldHarvestAction struct {
	AP           int
	Harvestables []ItemOption
}

// GiveBuildingAction holds items that can be placed in a building/stockpile.
type GiveBuildingAction struct {
	MaxCount  int
	Giveables []Option
}

// TakeBuildingAction holds items that can be taken from a building/stockpile.
type TakeBuildingAction struct {
	MaxCount  int
	Takeables []Option
}

// GivePlayerAction holds items and player targets for giving items.
type GivePlayerAction struct {
	MaxCount  int
	Giveables []Option
	Targets   []TargetOption
}

// KickOutAction holds dazed people who can be kicked outside an interior tile.
type KickOutAction struct {
	AP     int
	People []TargetOption
}

// SettlementKickAction holds dazed settlement members a leader can evict.
type SettlementKickAction struct {
	AP     int
	People []TargetOption
}

// RepairAction holds repair button text, description, and AP cost.
type RepairAction struct {
	AP          int
	ButtonText  string
	Description string
}

// ReviveSelfAction holds the state of the self-revive banner for a dazed player.
type ReviveSelfAction struct {
	AP                       int
	StartingHP               int
	TooSoon                  bool
	AvailableOn              time.Time
	InInhospitableSettlement bool
	IsInHospital             bool
}

// SacrificeAction holds shrine sacrifice choices.
type SacrificeAction struct {
	AP      int
	Accepts []SacrificeOption
}

// UsePlayerAction holds usable items and player targets.
type UsePlayerAction struct {
	AP      int
	Usables []ItemOption
	Targets []TargetOption
}

// UseSelfAction holds usable items for self-use.
type UseSelfAction struct {
	AP      int
	Usables []ItemOption
}

// WriteAction holds the current inscription text and AP cost.
type WriteAction struct {
	AP      int
	Message string
}

// AvailableActions holds every action available to the active character on
// their current tile, mirroring apps/game/middleware/available_actions.coffee.
//
// Coffee: data/actions/_default.coffee
// Coffee: apps/game/middleware/available_actions.coffee
type AvailableActions struct {
	Counts ActionCounts

	// Location tab
	Chop         *SimpleAction
	Quarry       *SimpleAction
	Fill         *SimpleAction
	Dig          *SimpleAction
	FieldSow     *FieldSowAction
	FieldWater   *FieldWaterAction
	FieldHarvest *FieldHarvestAction
	Search       *SimpleAction

	// Building tab
	Build          *BuildAction
	Repair         *RepairAction
	AttackBuilding *AttackBuildingAction
	GiveBuilding   *GiveBuildingAction
	TakeBuilding   *TakeBuildingAction
	KickOut        *KickOutAction
	SettlementKick *SettlementKickAction
	SettlementJoin *SimpleAction
	Write          *WriteAction
	Sacrifice      *SacrificeAction

	// Target tab
	AttackPlayer *AttackPlayerAction
	UsePlayer    *UsePlayerAction
	GivePlayer   *GivePlayerAction

	// Self tab (and dazed banner)
	UseSelf    *UseSelfAction
	Craft      *CraftAction
	Drop       *DropAction
	ReviveSelf *ReviveSelfAction
}

// ActionInput gathers the preloaded state needed to compute AvailableActions
// without running any SQL inside the rules layer.
type ActionInput struct {
	Data           *data.Data
	Now            time.Time
	Season         data.Season
	Character      *store.Character
	Skills         map[string]bool
	Items          []store.ItemStack
	Tile           *store.Tile
	TileItems      []store.ItemStack
	VisiblePeople  []*store.Character // visible players on tile (excluding self)
	Creatures      []*store.Character // creatures on tile
	TileSettlement *store.Settlement  // settlement owning Tile, if any
	DazedMembers   []*store.Character // dazed members of TileSettlement (for settlement_kick)
}

// ComputeAvailableActions evaluates all 25 actions for the current character and tile.
//
// Coffee: data/actions/*.coffee
func ComputeAvailableActions(in ActionInput) *AvailableActions {
	d := in.Data
	char := in.Character
	tile := in.Tile
	skills := in.Skills
	if skills == nil {
		skills = map[string]bool{}
	}
	inv := make(map[string]int, len(in.Items))
	maxInvCount := 0
	for _, st := range in.Items {
		inv[st.ItemID] = st.Count
		if st.Count > maxInvCount {
			maxInvCount = st.Count
		}
	}

	tileActionSet := make(map[string]bool)
	for _, key := range CalculateTileActions(d, tile, in.Season) {
		tileActionSet[key] = true
	}

	a := &AvailableActions{}

	// --- Location actions ---
	if tileActionSet["chop"] {
		ap := 8
		if skills["lumberjack"] {
			ap = 4
		}
		a.Chop = &SimpleAction{AP: ap}
		a.Counts.Location++
	}
	if tileActionSet["quarry"] && skills["quarrying"] {
		a.Quarry = &SimpleAction{AP: 4}
		a.Counts.Location++
	}
	if tileActionSet["fill"] {
		a.Fill = &SimpleAction{AP: 1}
		a.Counts.Location++
	}
	if tileActionSet["dig"] && skills["foraging"] {
		a.Dig = &SimpleAction{AP: 2}
		a.Counts.Location++
	}
	if tileActionSet["field_sow"] {
		// Coffee: data/actions/field_sow.coffee (requires count > 10)
		var plantables []Option
		for _, st := range sortedByItemName(d, in.Items) {
			it := d.Items[st.ItemID]
			if it != nil && it.HasTag("plantable") && st.Count > 10 {
				plantables = append(plantables, Option{
					Value: it.ID,
					Label: fmt.Sprintf("10x %s", it.Name),
				})
			}
		}
		if len(plantables) > 0 {
			a.FieldSow = &FieldSowAction{AP: 15, Plantables: plantables}
			a.Counts.Location++
		}
	}
	if tileActionSet["field_water"] && tile != nil && !tile.Watered {
		var waterables []ItemOption
		for _, st := range sortedByItemName(d, in.Items) {
			it := d.Items[st.ItemID]
			if it != nil && it.HasTag("water") {
				waterables = append(waterables, ItemOption{ID: it.ID, Name: it.Name})
			}
		}
		if len(waterables) > 0 {
			a.FieldWater = &FieldWaterAction{AP: 1, Waterables: waterables}
			a.Counts.Location++
		}
	}
	if tileActionSet["field_harvest"] {
		var harvestables []ItemOption
		for _, st := range sortedByItemName(d, in.Items) {
			it := d.Items[st.ItemID]
			if it != nil && it.HasTag("harvest") {
				harvestables = append(harvestables, ItemOption{ID: it.ID, Name: it.Name})
			}
		}
		if len(harvestables) > 0 {
			a.FieldHarvest = &FieldHarvestAction{AP: 16, Harvestables: harvestables}
			a.Counts.Location++
		}
	}
	// Search: always checked; hidden if resolved terrain or building has tag "visible_inventory".
	resBuilding, resTerrain := ResolveTileBuildingAndTerrain(d, tile)
	hasVisibleInv := (resTerrain != nil && resTerrain.HasTag("visible_inventory")) ||
		(resBuilding != nil && resBuilding.HasTag("visible_inventory"))
	if !hasVisibleInv {
		a.Search = &SimpleAction{AP: 1}
		a.Counts.Location++
	}

	// --- Building actions ---
	if bAct := computeBuildAction(d, char, skills, inv, tile); bAct != nil {
		a.Build = bAct
		a.Counts.Building++
	}
	if rAct := computeRepairAction(d, char, skills, inv, tile); rAct != nil {
		a.Repair = rAct
		a.Counts.Building++
	}
	if tile != nil && tile.Building != "" && char.Z == 0 {
		weapons := sortedWeaponOptions(d, skills, in.Items, true)
		if len(weapons) > 0 {
			a.AttackBuilding = &AttackBuildingAction{AP: 5, Weapons: weapons}
			a.Counts.Building++
		}
	}
	if tileActionSet["give_building"] {
		giveables := droppableOptionsByName(d, in.Items)
		if len(giveables) > 0 {
			a.GiveBuilding = &GiveBuildingAction{MaxCount: max(1, maxInvCount), Giveables: giveables}
			a.Counts.Building++
		}
	}
	if tileActionSet["take_building"] && len(in.TileItems) > 0 {
		maxTileCount := 0
		var takeables []Option
		for _, st := range sortedByItemName(d, in.TileItems) {
			it := d.Items[st.ItemID]
			if it == nil {
				continue
			}
			if st.Count > maxTileCount {
				maxTileCount = st.Count
			}
			takeables = append(takeables, Option{Value: it.ID, Label: itemTotalLabel(it, st.Count)})
		}
		if len(takeables) > 0 {
			a.TakeBuilding = &TakeBuildingAction{MaxCount: max(1, maxTileCount), Takeables: takeables}
			a.Counts.Building++
		}
	}
	// Kick out dazed players from an interior tile (z == 1).
	// Rendered on the Building tab (actions-building.pug), so counted under Building.
	if tile != nil && tile.Z == 1 {
		var dazed []TargetOption
		for _, p := range in.VisiblePeople {
			if p.HP <= 0 {
				dazed = append(dazed, TargetOption{ID: p.ID, Name: p.Name})
			}
		}
		if len(dazed) > 0 {
			a.KickOut = &KickOutAction{AP: 5, People: dazed}
			a.Counts.Building++
		}
	}
	if tileActionSet["settlement_kick"] &&
		tile != nil && tile.SettlementID != 0 &&
		char.SettlementID == tile.SettlementID &&
		char.HP > 0 &&
		in.TileSettlement != nil && in.TileSettlement.LeaderID == char.ID {
		cutoff := ActivePlayerCutoff(in.Now)
		people := make([]TargetOption, 0, len(in.DazedMembers))
		for _, m := range in.DazedMembers {
			label := m.Name
			if m.Banned {
				label += " [BANNED]"
			} else if m.LastAction.Before(cutoff) {
				label += " [Inactive]"
			}
			people = append(people, TargetOption{ID: m.ID, Name: label})
		}
		if len(people) > 0 {
			a.SettlementKick = &SettlementKickAction{AP: 25, People: people}
			a.Counts.Building++
		}
	}
	if tileActionSet["settlement_join"] && char.SettlementID == 0 && char.HP > 0 {
		a.SettlementJoin = &SimpleAction{AP: 25}
		a.Counts.Building++
	}
	if tileActionSet["write"] && hasTaggedItem(d, in.Items, "write") {
		msg := ""
		if tile != nil {
			msg = tile.Writing
		}
		a.Write = &WriteAction{AP: 3, Message: msg}
		a.Counts.Building++
	}
	if tileActionSet["sacrifice"] &&
		tile != nil && tile.SettlementID != 0 &&
		char.SettlementID == tile.SettlementID && !char.SettlementProvisional {
		if b := d.Buildings[tile.Building]; b != nil && len(b.Sacrifice) > 0 {
			keys := make([]string, 0, len(b.Sacrifice))
			for k := range b.Sacrifice {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			accepts := make([]SacrificeOption, 0, len(keys))
			for _, k := range keys {
				spec := b.Sacrifice[k]
				name := k
				if it := d.Items[k]; it != nil {
					name = it.Name
				}
				accepts = append(accepts, SacrificeOption{
					ItemID:   k,
					ItemName: name,
					Count:    spec.Count,
					Favor:    spec.Favor,
				})
			}
			a.Sacrifice = &SacrificeAction{AP: 1, Accepts: accepts}
			a.Counts.Building++
		}
	}

	// --- Target actions ---
	if len(in.VisiblePeople) > 0 || len(in.Creatures) > 0 {
		var targets []Option
		for _, p := range in.VisiblePeople {
			targets = append(targets, Option{Value: fmt.Sprintf("%d", p.ID), Label: p.Name})
		}
		for _, c := range in.Creatures {
			label := c.Name
			if cr := d.Creatures[c.CreatureType]; cr != nil {
				label = cr.Name
			}
			targets = append(targets, Option{Value: fmt.Sprintf("%d", c.ID), Label: label})
		}
		weapons := sortedWeaponOptions(d, skills, in.Items, false)
		if len(targets) > 0 && len(weapons) > 0 {
			a.AttackPlayer = &AttackPlayerAction{AP: 1, Targets: targets, Weapons: weapons}
			a.Counts.Target++
		}
	}

	usables := usableItemOptions(d, in.Items)
	playerTargets := make([]TargetOption, 0, len(in.VisiblePeople))
	for _, p := range in.VisiblePeople {
		playerTargets = append(playerTargets, TargetOption{ID: p.ID, Name: p.Name})
	}
	if len(playerTargets) > 0 && len(usables) > 0 {
		a.UsePlayer = &UsePlayerAction{AP: 1, Usables: usables, Targets: playerTargets}
		a.Counts.Target++
	}
	if len(playerTargets) > 0 {
		giveables := droppableOptionsByName(d, in.Items)
		if len(giveables) > 0 {
			a.GivePlayer = &GivePlayerAction{
				MaxCount:  max(1, maxInvCount),
				Giveables: giveables,
				Targets:   playerTargets,
			}
			a.Counts.Target++
		}
	}

	// --- Self actions ---
	if len(usables) > 0 {
		a.UseSelf = &UseSelfAction{AP: 1, Usables: usables}
		a.Counts.Self++
	}
	if craftAct := computeCraftAction(d, char, skills, inv, tile); craftAct != nil {
		a.Craft = craftAct
		a.Counts.Self++
	}
	if droppables := droppableOptionsByWeight(d, in.Items); len(droppables) > 0 {
		a.Drop = &DropAction{MaxCount: max(1, maxInvCount), Droppables: droppables}
		a.Counts.Self++
	}
	if char.HP <= 0 {
		a.ReviveSelf = computeReviveSelf(d, char, skills, tile, in.Now)
	}

	return a
}

func computeBuildAction(d *data.Data, char *store.Character, skills map[string]bool, inv map[string]int, tile *store.Tile) *BuildAction {
	if tile == nil || tile.Z != 0 {
		return nil
	}
	var cur *data.Building
	if tile.Building != "" {
		cur = d.Buildings[tile.Building]
	}
	if cur != nil && len(cur.UpgradeableTo) == 0 {
		return nil
	}

	submitText := "Build"
	var keys []string
	if cur != nil {
		submitText = "Upgrade"
		keys = slices.Clone(cur.UpgradeableTo)
	} else {
		for _, id := range d.BuildingIDs {
			if !d.Buildings[id].Upgrade {
				keys = append(keys, id)
			}
		}
	}

	var options []Option
	for _, key := range keys {
		b := d.Buildings[key]
		if b == nil || b.Build == nil {
			continue
		}
		if b.Build.Takes.Developer {
			continue
		}
		craftable, hard := CanTake(d, char, skills, inv, tile, b.Build.Takes)
		if hard {
			continue
		}
		var sb strings.Builder
		if craftable {
			sb.WriteString("✅ ")
		} else {
			sb.WriteString("❌ ")
		}
		sb.WriteString(b.Name)
		if len(b.Build.Takes.Items) > 0 {
			fmt.Fprintf(&sb, " (%d AP", b.Build.Takes.AP)
			for _, itemID := range sortedMapKeys(b.Build.Takes.Items) {
				name := itemID
				if it := d.Items[itemID]; it != nil {
					name = it.Name
				}
				fmt.Fprintf(&sb, ", %dx %s", b.Build.Takes.Items[itemID], name)
			}
			sb.WriteString(")")
		} else if b.Build.Takes.AP > 0 {
			fmt.Fprintf(&sb, " (%d AP)", b.Build.Takes.AP)
		}
		options = append(options, Option{Value: key, Label: sb.String()})
	}
	if len(options) == 0 {
		return nil
	}
	return &BuildAction{SubmitText: submitText, Buildings: options}
}

func computeRepairAction(d *data.Data, char *store.Character, skills map[string]bool, inv map[string]int, tile *store.Tile) *RepairAction {
	if tile == nil || tile.Z != 0 || tile.Building == "" {
		return nil
	}
	b := d.Buildings[tile.Building]
	if b == nil || b.Repair == nil || tile.HP >= b.MaxHP() {
		return nil
	}
	_, hard := CanTake(d, char, skills, inv, tile, b.Repair.Takes)
	if hard {
		return nil
	}
	var sb strings.Builder
	if len(b.Repair.Takes.Items) > 0 {
		fmt.Fprintf(&sb, "%d AP", b.Repair.Takes.AP)
		for _, itemID := range sortedMapKeys(b.Repair.Takes.Items) {
			name := itemID
			if it := d.Items[itemID]; it != nil {
				name = it.Name
			}
			fmt.Fprintf(&sb, ", %dx %s", b.Repair.Takes.Items[itemID], name)
		}
	} else if b.Repair.Takes.AP > 0 {
		fmt.Fprintf(&sb, "%d AP", b.Repair.Takes.AP)
	}
	fmt.Fprintf(&sb, " (+%d HP)", b.Repair.Gives.TileHP)

	btn := b.RepairButton
	if btn == "" {
		btn = "Repair"
	}
	ap := b.Repair.Takes.AP
	if ap == 0 {
		ap = 1
	}
	return &RepairAction{
		AP:          ap,
		ButtonText:  btn,
		Description: sb.String(),
	}
}

func computeCraftAction(d *data.Data, char *store.Character, skills map[string]bool, inv map[string]int, tile *store.Tile) *CraftAction {
	var recipes []CraftRecipeOption
	for _, id := range d.ItemIDs {
		it := d.Items[id]
		if it == nil || it.Craft == nil {
			continue
		}
		rec := EffectiveCraftRecipe(skills, tile, it)
		if rec.Takes.Developer {
			continue
		}
		craftable, hard := CanTake(d, char, skills, inv, tile, rec.Takes)
		if hard {
			continue
		}
		takesItems := make([]store.ItemStack, 0, len(rec.Takes.Items))
		for _, k := range sortedMapKeys(rec.Takes.Items) {
			takesItems = append(takesItems, store.ItemStack{ItemID: k, Count: rec.Takes.Items[k]})
		}
		recipes = append(recipes, CraftRecipeOption{
			ID:        it.ID,
			Name:      it.Name,
			Craftable: craftable,
			AP:        rec.Takes.AP,
			Tools:     rec.Takes.Tools,
			Items:     takesItems,
			Gives:     rec.Gives,
		})
	}
	if len(recipes) == 0 {
		return nil
	}
	return &CraftAction{Recipes: recipes}
}

func computeReviveSelf(d *data.Data, char *store.Character, skills map[string]bool, tile *store.Tile, now time.Time) *ReviveSelfAction {
	lastDeath := char.LastAction
	if char.LastDeath != nil {
		lastDeath = *char.LastDeath
	}
	availableOn := lastDeath.Add(reviveCounterHours * time.Hour)
	tooSoon := availableOn.After(now)

	isInHospital := false
	if tile != nil && tile.Z != 0 && char.SettlementID != 0 && char.SettlementID == tile.SettlementID {
		if t := d.Terrains[tile.Terrain]; t != nil && slices.Contains(t.Actions, "revive_self") {
			isInHospital = true
		}
	}
	inInhospitable := (tile != nil && tile.SettlementID != 0 && char.SettlementID != tile.SettlementID) || char.SettlementProvisional

	if char.RevivableHP != nil {
		return &ReviveSelfAction{
			AP:                       0,
			StartingHP:               *char.RevivableHP,
			IsInHospital:             isInHospital,
			InInhospitableSettlement: inInhospitable,
		}
	}
	if tooSoon {
		return &ReviveSelfAction{
			TooSoon:     true,
			AvailableOn: availableOn,
		}
	}
	if inInhospitable {
		return &ReviveSelfAction{
			InInhospitableSettlement: true,
		}
	}
	if isInHospital {
		ap := 24
		if skills["hospitaller"] {
			ap = 12
		}
		hp := 20
		if skills["medicine"] {
			hp = 30
		}
		return &ReviveSelfAction{
			AP:           ap,
			StartingHP:   hp,
			IsInHospital: true,
		}
	}
	return &ReviveSelfAction{
		AP:         48,
		StartingHP: 10,
	}
}

func sortedWeaponOptions(d *data.Data, skills map[string]bool, items []store.ItemStack, buildingOnly bool) []Option {
	hasSkill := func(s string) bool { return skills[s] }

	type entry struct {
		id       string
		name     string
		efficacy float64
		label    string
	}
	// Prepend intrinsic fist, matching attack_player.coffee & attack_building.coffee.
	stacks := make([]store.ItemStack, 0, len(items)+1)
	stacks = append(stacks, store.ItemStack{ItemID: "fist", Count: 1})
	stacks = append(stacks, items...)

	seen := make(map[string]bool)
	var entries []entry
	for _, st := range stacks {
		if seen[st.ItemID] {
			continue
		}
		it := d.Items[st.ItemID]
		if it == nil || !it.HasTag("weapon") {
			continue
		}
		if buildingOnly && !it.HasTag("attack:building") {
			continue
		}
		seen[st.ItemID] = true
		acc := it.Accuracy(hasSkill)
		dmg := it.Damage(hasSkill)
		entries = append(entries, entry{
			id:       it.ID,
			name:     it.Name,
			efficacy: acc * float64(dmg),
			label:    fmt.Sprintf("%s (%d%%, %d DMG)", it.Name, int(math.Floor(acc*100)), dmg),
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].efficacy != entries[j].efficacy {
			return entries[i].efficacy > entries[j].efficacy
		}
		return entries[i].name < entries[j].name
	})
	out := make([]Option, len(entries))
	for i, e := range entries {
		out[i] = Option{Value: e.id, Label: e.label}
	}
	return out
}

func usableItemOptions(d *data.Data, items []store.ItemStack) []ItemOption {
	var out []ItemOption
	for _, st := range sortedByItemName(d, items) {
		it := d.Items[st.ItemID]
		if it != nil && st.Count > 0 && it.HasTag("usable") {
			out = append(out, ItemOption{ID: it.ID, Name: it.Name})
		}
	}
	return out
}

func droppableOptionsByName(d *data.Data, items []store.ItemStack) []Option {
	var out []Option
	for _, st := range sortedByItemName(d, items) {
		it := d.Items[st.ItemID]
		if it == nil || it.NoDrop || it.Intrinsic {
			continue
		}
		out = append(out, Option{Value: it.ID, Label: itemTotalLabel(it, st.Count)})
	}
	return out
}

func droppableOptionsByWeight(d *data.Data, items []store.ItemStack) []Option {
	sorted := sortedByItemName(d, items)
	sort.SliceStable(sorted, func(i, j int) bool {
		wi := dropSortWeight(d, sorted[i])
		wj := dropSortWeight(d, sorted[j])
		return wi > wj
	})
	var out []Option
	for _, st := range sorted {
		it := d.Items[st.ItemID]
		if it == nil || it.NoDrop || it.Intrinsic {
			continue
		}
		out = append(out, Option{Value: it.ID, Label: itemTotalLabel(it, st.Count)})
	}
	return out
}

func dropSortWeight(d *data.Data, st store.ItemStack) int {
	w := 0
	if it := d.Items[st.ItemID]; it != nil {
		w = it.Weight
	}
	return st.Count + st.Count*w
}

func itemTotalLabel(it *data.Item, count int) string {
	if count > 1 && it.Plural != "" {
		return fmt.Sprintf("%s (%dx total)", it.Plural, count)
	}
	return fmt.Sprintf("%s (%dx total)", it.Name, count)
}

func hasTaggedItem(d *data.Data, items []store.ItemStack, tag string) bool {
	for _, st := range items {
		if st.Count > 0 {
			if it := d.Items[st.ItemID]; it != nil && it.HasTag(tag) {
				return true
			}
		}
	}
	return false
}

func sortedByItemName(d *data.Data, items []store.ItemStack) []store.ItemStack {
	out := slices.Clone(items)
	sort.Slice(out, func(i, j int) bool {
		ni, nj := out[i].ItemID, out[j].ItemID
		if it := d.Items[ni]; it != nil {
			ni = it.Name
		}
		if it := d.Items[nj]; it != nil {
			nj = it.Name
		}
		if ni != nj {
			return ni < nj
		}
		return out[i].ItemID < out[j].ItemID
	})
	return out
}

func sortedMapKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
