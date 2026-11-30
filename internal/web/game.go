// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"fmt"
	"html/template"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
)

var chatEntryTips = []string{
	"/whisper @PLAYER pssst",
	"/w @PLAYER pssst",
	"/t @PLAYER pssst",
	"/shout howdy folks nearby",
	"/ooc oh hai all active players",
	"/emote wave hello",
	"/me wave hello",
	"/settlement oh hai fellow settlement members",
	"/g oh hai fellow settlement members",
}

type bannedViewData struct {
	Email string
}

type gameLayoutData struct {
	Nav                 string
	DisplayName         string
	IsDeveloper         bool
	Character           *store.Character
	CharacterSettlement *store.Settlement
}

type topStatView struct {
	Label      string
	Title      string
	ColorClass string
	Current    string
	Max        string
	Pct        int
	Content    string
}

type gridCreatureView struct {
	Name   string
	ShowHP bool
	HP     int
	HPMax  int
}

type gridCellView struct {
	IsCenter     bool
	NoSeason     bool
	Style        string
	Direction    string
	Passable     bool
	ShowCost     bool
	CostText     string
	BuildingName string
	PeopleCount  int
	Creatures    []gridCreatureView
}

type flavorPersonView struct {
	Prefix     string
	Class      string
	Slug       string
	Name       string
	Recovering bool
	Dazed      bool
	ShowHP     bool
	HP         int
	HPMax      int
}

type flavorItemView struct {
	Prefix string
	Count  int
	Name   string
}

type inventoryItemView struct {
	Label string
	Count int
}

type buildingHPBarView struct {
	Label   string
	Current int
	Max     int
	Pct     int
}

type occupancyBarView struct {
	Current  int
	Max      int
	Pct      int
	Exceeded bool
}

type chatMessageView struct {
	ID         int
	Type       string
	Volume     string
	SenderID   int
	SenderName string
	SenderSlug string
	Text       string
	TimeAgo    string
	Payload    game.MessagePayload

	IsSelfSender    bool
	IsSelfTarget    bool
	ViewerHasTriage bool

	AnnouncementHTML      template.HTML
	WeaponName            string
	WeaponHitVerb         string
	WeaponMissVerb        string
	WeaponIngVerb         string
	WeaponSuppressArticle bool
	TargetCreatureName    string
	LootText              string
	FoodName              string
	BuildingName          string
	BrokenItemNames       []string
	BrokenSingleName      string
	ToolName              string
	GivesText             string
	FoundName             string
	ItemName              string
	RepairSuccessYou      string
	RepairSuccessNearby   string
	RepairHP              int
	SearchOddsText        string
	SettledSlug           string
	SettledName           string
}

type gamePageData struct {
	gameLayoutData

	Time                       game.GameTime
	SeasonLower                string
	RegionName                 string
	CenterSettlement           *store.Settlement
	TopStats                   []topStatView
	Grid                       [5][5]gridCellView
	TerrainDescription         string
	CenterPeople               []flavorPersonView
	VisibleGroundItems         []flavorItemView
	VisibleInventoryInBuilding bool
	BuildingNameLower          string
	Writing                    string
	ErrorMessage               string

	BuildingHPBar *buildingHPBarView
	OccupancyBar  *occupancyBarView

	Actions                *game.AvailableActions
	CraftOptions           []game.Option
	GiveBuildingCounts     []int
	TakeBuildingCounts     []int
	GivePlayerCounts       []int
	DropCounts             []int
	ReviveAvailableMillis  int64
	ReviveAvailableFromNow string

	Inventory   []inventoryItemView
	Level       int
	XPWarrior   string
	XPCrafter   string
	XPHerbalist string
	XPWanderer  string

	ChatTip    string
	ChatOrigin string
	Messages   []chatMessageView
}

// handleGame renders the main game screen for an authenticated character.
//
// Coffee: apps/game/routes/game.coffee, apps/game/middleware/auth.coffee
func (s *server) handleGame(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "database not configured", http.StatusServiceUnavailable)
		return
	}
	v, ok := s.loadAndTrack(w, r)
	if !ok {
		return
	}
	if v.Character == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if v.Character.Banned {
		s.templates.renderStandalone(w, "banned.html", bannedViewData{Email: v.Character.Email})
		return
	}

	now := s.clock().UTC()
	var gv *game.GameView
	err := s.store.View(r.Context(), func(tx *store.Tx) error {
		var err error
		gv, err = game.LoadGameView(tx, s.data, now, v.Character.ID)
		return err
	})
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	vm := s.buildGamePageData(gv, v, r.URL.Query().Get("error"))
	s.templates.renderGame(w, "game.html", vm)
}

func (s *server) buildGamePageData(gv *game.GameView, v viewer, errMsg string) gamePageData {
	d := s.data
	char := gv.Character
	now := gv.Time.Now
	hasTriage := gv.SkillSet["triage"]

	// Navbar display name: title badge > settlement > plain name.
	displayName := char.Name
	if char.Title != "" {
		if badge := d.Badges[char.Title]; badge != nil {
			displayName = char.Name + badge.Title
		}
	} else if gv.CharacterSettlement != nil {
		displayName = char.Name + " from " + gv.CharacterSettlement.Name
	}

	// Region name.
	regionName := "The Wilderness"
	if gv.Center.Tile != nil && gv.Center.Tile.Region != "" {
		if reg := d.Regions[gv.Center.Tile.Region]; reg != nil {
			regionName = reg.Name
		}
	}

	// Top HUD progress bars.
	hpContent := fmt.Sprintf("%d/%d", char.HP, char.HPMax)
	if char.HP <= 0 {
		hpContent = "Dazed"
	}
	apFloor := math.Floor(char.AP())
	weightTitle := ""
	if gv.Weight > game.MaxDisplayWeight {
		weightTitle = "You are encumbered – movement will cost double AP."
	}
	topStats := []topStatView{
		{
			Label:      "HP",
			ColorClass: "progress-bar-danger",
			Current:    formatRounded(float64(char.HP)),
			Max:        formatRounded(float64(char.HPMax)),
			Pct:        progressPct(float64(char.HP), float64(char.HPMax)),
			Content:    hpContent,
		},
		{
			Label:      "AP",
			Title:      "+" + formatRounded(gv.Recovery) + " AP/hour",
			ColorClass: "progress-bar-success",
			Current:    formatRounded(apFloor),
			Max:        "100",
			Pct:        progressPct(apFloor, 100),
			Content:    fmt.Sprintf("%s/100", formatRounded(apFloor)),
		},
		{
			Label:      "Hunger",
			ColorClass: "progress-bar-warning",
			Current:    formatRounded(float64(char.Hunger)),
			Max:        "3",
			Pct:        progressPct(float64(char.Hunger), 3),
			Content:    fmt.Sprintf("%s/3", formatRounded(float64(char.Hunger))),
		},
		{
			Label:      "Weight",
			Title:      weightTitle,
			ColorClass: "progress-bar-default",
			Current:    formatRounded(float64(gv.Weight)),
			Max:        strconv.Itoa(game.MaxDisplayWeight),
			Pct:        progressPct(float64(gv.Weight), float64(game.MaxDisplayWeight)),
			Content:    gv.Encumbrance,
		},
	}

	// 5x5 map grid.
	var grid [5][5]gridCellView
	for row := range 5 {
		for col := range 5 {
			tv := gv.Grid[row][col]
			cell := gridCellView{
				IsCenter:    tv.IsCenter,
				NoSeason:    tv.Terrain != nil && tv.Terrain.NoSeason,
				Style:       tv.Style,
				Direction:   tv.Direction,
				Passable:    tv.Passable,
				ShowCost:    tv.Cost != 1,
				CostText:    formatRounded(tv.Cost),
				PeopleCount: len(tv.People),
			}
			if tv.Building != nil {
				cell.BuildingName = tv.Building.Name
			}
			for _, cr := range tv.Creatures {
				cell.Creatures = append(cell.Creatures, gridCreatureView{
					Name:   cr.Creature.Name,
					ShowHP: hasTriage && cr.Character.HP < cr.Character.HPMax,
					HP:     cr.Character.HP,
					HPMax:  cr.Character.HPMax,
				})
			}
			grid[row][col] = cell
		}
	}

	// Flavor: description, people, visible ground/building inventory, writing.
	terrainDesc := ""
	if gv.Terrain != nil {
		watered := gv.Center.Tile != nil && gv.Center.Tile.Watered
		terrainDesc = gv.Terrain.Describe(gv.Time.Season, watered)
	}
	centerPeople := make([]flavorPersonView, len(gv.Center.People))
	for i, p := range gv.Center.People {
		cls := "neutral"
		if p.SettlementID != 0 && char.SettlementID != 0 && p.SettlementID == char.SettlementID {
			cls = "ally"
		}
		recovering := p.HP < p.HPMax && p.RevivableHP != nil
		dazed := p.HP < p.HPMax && !recovering && p.HP <= 0
		showHP := p.HP < p.HPMax && !recovering && !dazed && hasTriage
		centerPeople[i] = flavorPersonView{
			Prefix:     listPrefix(i, len(gv.Center.People)),
			Class:      cls,
			Slug:       p.Slug,
			Name:       p.Name,
			Recovering: recovering,
			Dazed:      dazed,
			ShowHP:     showHP,
			HP:         p.HP,
			HPMax:      p.HPMax,
		}
	}

	buildingNameLower := "building"
	if gv.Building != nil {
		buildingNameLower = strings.ToLower(gv.Building.Name)
	}
	var visibleGroundItems []flavorItemView
	visibleInBuilding := gv.Building != nil && gv.Building.HasTag("visible_inventory")
	visibleInTerrain := gv.Terrain != nil && gv.Terrain.HasTag("visible_inventory")
	if len(gv.Center.Items) > 0 && (visibleInBuilding || visibleInTerrain) {
		visibleGroundItems = make([]flavorItemView, len(gv.Center.Items))
		for i, st := range gv.Center.Items {
			name := st.ItemID
			if it := d.Items[st.ItemID]; it != nil {
				name = it.Name
			}
			visibleGroundItems[i] = flavorItemView{
				Prefix: listPrefix(i, len(gv.Center.Items)),
				Count:  st.Count,
				Name:   name,
			}
		}
	}
	writing := ""
	if gv.Center.Tile != nil {
		writing = strings.TrimSpace(gv.Center.Tile.Writing)
	}

	// Building HP and Occupancy bars.
	var buildingHPBar *buildingHPBarView
	if gv.Building != nil && gv.Building.MaxHP() > 0 {
		curHP := 0
		if gv.Exterior != nil {
			curHP = gv.Exterior.HP
		} else if gv.Center.Tile != nil {
			curHP = gv.Center.Tile.HP
		}
		maxHP := gv.Building.MaxHP()
		hpLabel := gv.Building.HPLabel
		if hpLabel == "" {
			hpLabel = "HP"
		}
		buildingHPBar = &buildingHPBarView{
			Label:   hpLabel,
			Current: curHP,
			Max:     maxHP,
			Pct:     progressPct(float64(curHP), float64(maxHP)),
		}
	}

	var occupancyBar *occupancyBarView
	if gv.Center.Tile != nil && gv.Center.Tile.Z == 1 && gv.Building != nil && gv.Building.MaxOccupancy > 0 {
		occ := len(gv.Center.People) + 1
		maxOcc := gv.Building.MaxOccupancy
		occupancyBar = &occupancyBarView{
			Current:  occ,
			Max:      maxOcc,
			Pct:      progressPct(float64(occ), float64(maxOcc)),
			Exceeded: occ > maxOcc,
		}
	}

	// Craft dropdown labels.
	var craftOptions []game.Option
	if gv.Actions.Craft != nil {
		craftOptions = make([]game.Option, len(gv.Actions.Craft.Recipes))
		for i, rec := range gv.Actions.Craft.Recipes {
			craftOptions[i] = game.Option{
				Value: rec.ID,
				Label: formatCraftRecipeLabel(d, rec),
			}
		}
	}

	// Quantity dropdown sequences.
	var giveBuildingCounts, takeBuildingCounts, givePlayerCounts, dropCounts []int
	if gv.Actions.GiveBuilding != nil && gv.Actions.GiveBuilding.MaxCount > 1 {
		giveBuildingCounts = quantityOptions(gv.Actions.GiveBuilding.MaxCount)
	}
	if gv.Actions.TakeBuilding != nil && gv.Actions.TakeBuilding.MaxCount > 1 {
		takeBuildingCounts = quantityOptions(gv.Actions.TakeBuilding.MaxCount)
	}
	if gv.Actions.GivePlayer != nil && gv.Actions.GivePlayer.MaxCount > 1 {
		givePlayerCounts = quantityOptions(gv.Actions.GivePlayer.MaxCount)
	}
	if gv.Actions.Drop != nil && gv.Actions.Drop.MaxCount > 1 {
		dropCounts = quantityOptions(gv.Actions.Drop.MaxCount)
	}

	// Revive self countdown fields.
	var reviveMillis int64
	var reviveFromNow string
	if gv.Actions.ReviveSelf != nil && gv.Actions.ReviveSelf.TooSoon {
		reviveMillis = gv.Actions.ReviveSelf.AvailableOn.UnixMilli()
		reviveFromNow = formatFromNow(gv.Actions.ReviveSelf.AvailableOn, now)
	}

	// Bottom inventory sorted by item name.
	invItems := make([]inventoryItemView, 0, len(gv.Items))
	type sortableInv struct {
		sortName string
		view     inventoryItemView
	}
	var sortedInv []sortableInv
	for _, st := range gv.Items {
		it := d.Items[st.ItemID]
		name := st.ItemID
		label := st.ItemID
		if it != nil {
			name = it.Name
			if st.Count == 1 || it.Plural == "" {
				label = it.Name
			} else {
				label = it.Plural
			}
		}
		sortedInv = append(sortedInv, sortableInv{
			sortName: name,
			view:     inventoryItemView{Label: label, Count: st.Count},
		})
	}
	sort.Slice(sortedInv, func(i, j int) bool {
		return sortedInv[i].sortName < sortedInv[j].sortName
	})
	for _, s := range sortedInv {
		invItems = append(invItems, s.view)
	}

	// Chat messages.
	msgs := make([]chatMessageView, len(gv.Messages))
	for i, m := range gv.Messages {
		msgs[i] = buildChatMessageView(d, m, char.ID, hasTriage, now)
	}

	return gamePageData{
		gameLayoutData: gameLayoutData{
			Nav:                 "game",
			DisplayName:         displayName,
			IsDeveloper:         v.Session != nil && v.Session.Developer,
			Character:           char,
			CharacterSettlement: gv.CharacterSettlement,
		},
		Time:                       gv.Time,
		SeasonLower:                strings.ToLower(string(gv.Time.Season)),
		RegionName:                 regionName,
		CenterSettlement:           gv.CenterSettlement,
		TopStats:                   topStats,
		Grid:                       grid,
		TerrainDescription:         terrainDesc,
		CenterPeople:               centerPeople,
		VisibleGroundItems:         visibleGroundItems,
		VisibleInventoryInBuilding: visibleInBuilding,
		BuildingNameLower:          buildingNameLower,
		Writing:                    writing,
		ErrorMessage:               errMsg,
		BuildingHPBar:              buildingHPBar,
		OccupancyBar:               occupancyBar,
		Actions:                    gv.Actions,
		CraftOptions:               craftOptions,
		GiveBuildingCounts:         giveBuildingCounts,
		TakeBuildingCounts:         takeBuildingCounts,
		GivePlayerCounts:           givePlayerCounts,
		DropCounts:                 dropCounts,
		ReviveAvailableMillis:      reviveMillis,
		ReviveAvailableFromNow:     reviveFromNow,
		Inventory:                  invItems,
		Level:                      len(gv.Skills) + 1,
		XPWarrior:                  formatWithCommas(char.XPWarrior),
		XPCrafter:                  formatWithCommas(char.XPCrafter),
		XPHerbalist:                formatWithCommas(char.XPHerbalist),
		XPWanderer:                 formatWithCommas(char.XPWanderer),
		ChatTip:                    chatEntryTips[s.rng.IntN(len(chatEntryTips))],
		ChatOrigin:                 "",
		Messages:                   msgs,
	}
}

// buildChatMessageView prepares a single chat/event message for chat_messages.html.
//
// Coffee: apps/game/middleware/chat_locals.coffee, apps/game/views/game/chat.pug
func buildChatMessageView(d *data.Data, gm game.GameMessage, viewerID int, viewerHasTriage bool, now time.Time) chatMessageView {
	raw := gm.Raw
	p := gm.Payload

	mv := chatMessageView{
		ID:              raw.ID,
		Type:            raw.Type,
		Volume:          raw.Volume,
		SenderID:        raw.SenderID,
		SenderName:      raw.SenderName,
		SenderSlug:      raw.SenderSlug,
		Text:            raw.Text,
		TimeAgo:         formatFromNow(raw.Sent, now),
		Payload:         p,
		IsSelfSender:    raw.SenderID != 0 && raw.SenderID == viewerID,
		IsSelfTarget:    p.TargetID != 0 && p.TargetID == viewerID,
		ViewerHasTriage: viewerHasTriage,
	}

	if raw.Type == "announcement" {
		if rendered, err := RenderMarkdown(raw.Text); err == nil {
			mv.AnnouncementHTML = rendered
		} else {
			mv.AnnouncementHTML = template.HTML(template.HTMLEscapeString(raw.Text))
		}
	}

	if p.Weapon != "" {
		mv.WeaponName = lookupItemName(d, p.Weapon)
		wc := ""
		if it := d.Items[p.Weapon]; it != nil {
			wc = it.WeaponClass
			mv.WeaponSuppressArticle = it.SuppressIndefiniteArticle
		}
		mv.WeaponHitVerb, mv.WeaponMissVerb, mv.WeaponIngVerb = weaponVerbs(wc)
	}
	if p.TargetCreature != "" {
		mv.TargetCreatureName = p.TargetCreature
		if cr := d.Creatures[p.TargetCreature]; cr != nil {
			mv.TargetCreatureName = cr.Name
		}
	}
	if len(p.Loot) > 0 {
		mv.LootText = describeLoot(d, p.Loot)
	}
	if p.Food != "" {
		mv.FoodName = lookupItemName(d, p.Food)
	}
	if p.Building != "" {
		mv.BuildingName = p.Building
		if b := d.Buildings[p.Building]; b != nil {
			mv.BuildingName = b.Name
			mv.RepairSuccessYou = b.RepairSuccessYou
			mv.RepairSuccessNearby = b.RepairSuccessNearby
		}
	}
	if len(p.Broken.Items) > 0 {
		mv.BrokenItemNames = make([]string, len(p.Broken.Items))
		for i, id := range p.Broken.Items {
			mv.BrokenItemNames[i] = lookupItemName(d, id)
		}
	}
	if p.BrokenItem != "" {
		mv.BrokenSingleName = lookupItemName(d, p.BrokenItem)
	}
	if p.Tool != "" {
		mv.ToolName = lookupItemName(d, p.Tool)
	}
	if p.Found != "" {
		mv.FoundName = lookupItemName(d, p.Found)
	}
	if p.Item != "" {
		mv.ItemName = lookupItemName(d, p.Item)
	}
	if p.Gives != nil {
		if len(p.Gives.Items) > 0 {
			mv.GivesText = describeGives(d, p.Gives.Items)
		}
		mv.RepairHP = p.Gives.TileHP
	}
	if p.TotalOdds != nil {
		odds := *p.TotalOdds
		switch {
		case odds == 0:
			mv.SearchOddsText = "This area appears to have been picked clean."
		case odds <= 0.1:
			mv.SearchOddsText = "This area appears to have very limited resources."
		case odds <= 0.2:
			mv.SearchOddsText = "This area appears to have limited resources."
		case odds <= 0.3:
			mv.SearchOddsText = "This area appears to have moderate resources."
		default:
			mv.SearchOddsText = "This area appears to have abundant resources."
		}
	}
	// settled / settled_nearby store slug/name in payload.Slug/Name (or SettlementSlug/Name).
	mv.SettledSlug = p.Slug
	if mv.SettledSlug == "" {
		mv.SettledSlug = p.SettlementSlug
	}
	mv.SettledName = p.Name
	if mv.SettledName == "" {
		mv.SettledName = p.SettlementName
	}

	return mv
}

func weaponVerbs(weaponClass string) (hit, miss, ing string) {
	switch weaponClass {
	case "blunt":
		return "cudgeled", "swung at", "cudgeling"
	case "slash":
		return "slashed", "swiped at", "slashing"
	case "stab":
		return "stabbed", "lunged at", "stabbing"
	default:
		return "attacked", "attacked", "attacking"
	}
}

func lookupItemName(d *data.Data, id string) string {
	if it := d.Items[id]; it != nil {
		return it.Name
	}
	return id
}

func describeItem(d *data.Data, itemID string, qty int) string {
	it := d.Items[itemID]
	if it == nil {
		if qty == 1 {
			return "a " + itemID
		}
		return fmt.Sprintf("%dx %s", qty, itemID)
	}
	if qty == 1 {
		if len(it.Name) > 0 && strings.ContainsRune("aeiou", rune(strings.ToLower(it.Name[:1])[0])) {
			return "an " + it.Name
		}
		return "a " + it.Name
	}
	plural := it.Plural
	if plural == "" {
		plural = it.Name
	}
	return fmt.Sprintf("%dx %s", qty, plural)
}

func describeList(arr []string) string {
	switch len(arr) {
	case 0:
		return ""
	case 1:
		return arr[0]
	case 2:
		return arr[0] + " and " + arr[1]
	default:
		return strings.Join(arr[:len(arr)-1], ", ") + ", and " + arr[len(arr)-1]
	}
}

func describeGives(d *data.Data, items map[string]int) string {
	keys := make([]string, 0, len(items))
	for k := range items {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = describeItem(d, k, items[k])
	}
	return describeList(parts)
}

func describeLoot(d *data.Data, loot map[string]int) string {
	keys := make([]string, 0, len(loot))
	for k := range loot {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		plural := k
		if it := d.Items[k]; it != nil {
			if it.Plural != "" {
				plural = it.Plural
			} else {
				plural = it.Name
			}
		}
		parts[i] = fmt.Sprintf("%dx %s", loot[k], plural)
	}
	return describeList(parts)
}

func formatCraftRecipeLabel(d *data.Data, rec game.CraftRecipeOption) string {
	var sb strings.Builder
	if rec.Craftable {
		sb.WriteString("✅ ")
	} else {
		sb.WriteString("❌ ")
	}
	sb.WriteString(describeGives(d, rec.Gives.Items))
	fmt.Fprintf(&sb, " (%d AP", rec.AP)
	for _, toolID := range rec.Tools {
		fmt.Fprintf(&sb, ", %s", lookupItemName(d, toolID))
	}
	for _, st := range rec.Items {
		fmt.Fprintf(&sb, ", %dx %s", st.Count, lookupItemName(d, st.ItemID))
	}
	sb.WriteString(")")
	return sb.String()
}

func listPrefix(i, total int) string {
	if i == 0 {
		return ""
	}
	if total == 2 {
		return " and "
	}
	if i == total-1 {
		return ", and "
	}
	return ", "
}

// quantityOptionsDense is how many consecutive counts (1, 2, ..., N)
// quantityOptions lists before it switches to coarser steps.
const quantityOptionsDense = 100

// quantityOptions returns the counts offered in a quantity dropdown for a
// stack of n items: every count from 1 to 100, then 1-2-5 steps (200, 500,
// 1000, ...) below n, then n itself. The CoffeeScript listed every count up
// to n, so a huge stack made /game render millions of <option>s (issue #6);
// this list never has more than about 160 entries.
func quantityOptions(n int) []int {
	if n <= quantityOptionsDense {
		return seq1(max(n, 0))
	}
	out := seq1(quantityOptionsDense)
	for step := quantityOptionsDense; step < n; {
		for _, mul := range [...]int{2, 5, 10} {
			v := step * mul
			if v/mul != step || v >= n {
				return append(out, n)
			}
			out = append(out, v)
		}
		step *= 10
	}
	return append(out, n)
}

func seq1(n int) []int {
	out := make([]int, n)
	for i := range n {
		out[i] = i + 1
	}
	return out
}

func round1(num float64) float64 {
	return math.Round(num*10) / 10
}

// formatRounded mirrors apps/game/app.coffee's Math.round(num * 10) / 10.
func formatRounded(num float64) string {
	return strconv.FormatFloat(round1(num), 'f', -1, 64)
}

func progressPct(cur, maxVal float64) int {
	if maxVal <= 0 {
		return 0
	}
	pct := int(math.Floor(round1(cur) / round1(maxVal) * 100))
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

// formatWithCommas mirrors apps/game/app.coffee's with_commas helper.
func formatWithCommas(n int) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.Itoa(n)
	if len(s) <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var sb strings.Builder
	if neg {
		sb.WriteByte('-')
	}
	rem := len(s) % 3
	if rem > 0 {
		sb.WriteString(s[:rem])
	}
	for i := rem; i < len(s); i += 3 {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(s[i : i+3])
	}
	return sb.String()
}

// formatDurationPhrase formats a non-negative duration using moment.js's humanize() thresholds.
func formatDurationPhrase(diff time.Duration) string {
	if diff < 0 {
		diff = -diff
	}
	secs := diff.Seconds()
	switch {
	case secs < 45:
		return "a few seconds"
	case secs < 90:
		return "a minute"
	case secs < 45*60:
		return fmt.Sprintf("%d minutes", int(math.Round(secs/60)))
	case secs < 90*60:
		return "an hour"
	case secs < 22*3600:
		return fmt.Sprintf("%d hours", int(math.Round(secs/3600)))
	case secs < 36*3600:
		return "a day"
	case secs < 26*86400:
		return fmt.Sprintf("%d days", int(math.Round(secs/86400)))
	case secs < 45*86400:
		return "a month"
	case secs < 320*86400:
		return fmt.Sprintf("%d months", int(math.Round(secs/(30*86400))))
	case secs < 548*86400:
		return "a year"
	default:
		return fmt.Sprintf("%d years", int(math.Round(secs/(365*86400))))
	}
}

// formatFromNow formats t relative to now using moment.js's fromNow() thresholds.
func formatFromNow(t, now time.Time) string {
	diff := now.Sub(t)
	future := diff < 0
	phrase := formatDurationPhrase(diff)
	if future {
		return "in " + phrase
	}
	return phrase + " ago"
}

// formatDateTooltip formats t as "Sep 12th, 2017 15:04 PM", matching moment's "MMM Do, YYYY H:mm A".
func formatDateTooltip(t time.Time) string {
	t = t.UTC()
	day := t.Day()
	suffix := "th"
	switch day % 100 {
	case 11, 12, 13:
		suffix = "th"
	default:
		switch day % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return fmt.Sprintf("%s %d%s, %d %s", t.Format("Jan"), day, suffix, t.Year(), t.Format("15:04 PM"))
}
