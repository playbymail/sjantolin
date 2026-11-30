// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package data holds Sjantolin's static game definitions (badges, buildings,
// creatures, items, regions, skills, skill trees, terrains, and embedded maps)
// and validates all cross-references at startup.
//
// Coffee: data/index.coffee
// Coffee: config.coffee
// Coffee: skill_tree.coffee
package data

// Core game constants from config.coffee.
const (
	APPerHour      = 3.0
	MaximumLevel   = 18
	MaximumSkills  = MaximumLevel - 1
	DefaultTerrain = "sea_deep"
	MaxAP          = 100.0
	StartingHP     = 50
	StartingHunger = 12
)

// Season is one of the four in-game seasons returned by time.js.
type Season string

const (
	Spring Season = "Spring"
	Summer Season = "Summer"
	Autumn Season = "Autumn"
	Winter Season = "Winter"
)

// AllSeasons lists the four seasons in calendar order.
var AllSeasons = []Season{Spring, Summer, Autumn, Winter}

// StartingItem is an item granted to every newly created character.
type StartingItem struct {
	Item  string
	Count int
}

// StartingItems mirrors config.coffee starting_items.
var StartingItems = []StartingItem{
	{Item: "ocarina", Count: 1},
}

// Badge is an achievable or granted character badge/title.
// Coffee: data/badges/*.coffee
type Badge struct {
	ID    string
	Name  string
	Title string
}

// Region is a named geographic area with creature spawn weights.
// Coffee: data/regions/*.coffee
type Region struct {
	ID            string
	Name          string
	BlockSpawning bool
	Spawn         map[string]float64 // creature ID -> spawn weight
}

// Skill is a learnable player skill.
// Coffee: data/skills/*.coffee
type Skill struct {
	ID                      string
	Name                    string
	Description             string
	WorkshopCarpentryHalfAP bool // carpentry.coffee craft hook
}

// SkillTree is one of the four root categories in data/skills/_tree.txt.
type SkillTree struct {
	ID     string
	Name   string
	Skills []*SkillNode
	All    []*SkillNode
}

// SkillNode is a node in a SkillTree with parent/ancestor/child links.
type SkillNode struct {
	ID        string
	Skill     *Skill
	Parent    *SkillNode
	Ancestors []*SkillNode
	Children  []*SkillNode
}

// RecipeTakes specifies the costs and requirements of crafting, building, or repairing.
type RecipeTakes struct {
	AP         int
	Developer  bool
	Settlement bool
	Buildings  []string       // required building(s) on tile
	Skill      string         // required skill ID
	TerrainTag string         // required terrain tag
	Tools      []string       // required tool item IDs (subject to break_odds)
	Items      map[string]int // consumed item IDs -> quantities
	Tags       []string       // recipe modifier tags (e.g., "carpentry:ap-reduction")
}

// RecipeGives specifies the outputs of crafting, building, or repairing.
type RecipeGives struct {
	Items  map[string]int // item ID -> quantity
	XP     map[string]int // xp category ("crafter", "herbalist", "wanderer", "warrior") -> amount
	TileHP int
}

// Recipe combines requirements and outputs for craft, build, or repair.
type Recipe struct {
	Takes RecipeTakes
	Gives RecipeGives
}

// SkillFloatBonus adds Bonus when the actor has Skill.
type SkillFloatBonus struct {
	Skill string
	Bonus float64
}

// SkillIntBonus adds Bonus when the actor has Skill.
type SkillIntBonus struct {
	Skill string
	Bonus int
}

// Item is an inventory or tile item definition.
// Coffee: data/items/*.coffee
type Item struct {
	ID                        string
	Name                      string
	Plural                    string
	NoPlural                  bool // fist.coffee has plural: false
	Tags                      []string
	Weight                    int
	NoDrop                    bool
	Intrinsic                 bool
	SuppressIndefiniteArticle bool

	WeaponClass     string
	BreakOdds       float64
	BaseAccuracy    float64
	AccuracyBonuses []SkillFloatBonus
	BaseDamage      int
	DamageBonuses   []SkillIntBonus

	// Healing / reviving amounts (thyme, honeycomb, poultice, tea).
	HealBase               int
	HealHerbLore           int
	HealHospitalMedicine   int
	ReviveBase             int
	ReviveHerbLore         int
	ReviveHospitalMedicine int

	// Seasonal search odds multipliers (or literal override for huckleberry Winter).
	SearchOddsMultiplier map[Season]float64
	WinterSearchLiteral  *float64

	// Watering a field with pot_water returns an empty pot.
	WaterFieldGives string

	// Crafting recipe and optional hospital+medicine AP reduction (tea, poultice).
	Craft                       *Recipe
	HospitalMedicineAPReduction int
}

// HasTag reports whether the item carries tag.
func (it *Item) HasTag(tag string) bool {
	for _, t := range it.Tags {
		if t == tag {
			return true
		}
	}
	return false
}

// Accuracy returns the weapon's hit chance (0..1) given the attacker's skills.
func (it *Item) Accuracy(hasSkill func(string) bool) float64 {
	chance := it.BaseAccuracy
	for _, b := range it.AccuracyBonuses {
		if hasSkill(b.Skill) {
			chance += b.Bonus
		}
	}
	return chance
}

// Damage returns the weapon's hit damage given the attacker's skills.
func (it *Item) Damage(hasSkill func(string) bool) int {
	dmg := it.BaseDamage
	for _, b := range it.DamageBonuses {
		if hasSkill(b.Skill) {
			dmg += b.Bonus
		}
	}
	return dmg
}

// ModifySearchOdds applies the item's seasonal modifier to base search odds.
func (it *Item) ModifySearchOdds(season Season, odds float64) float64 {
	if season == Winter && it.WinterSearchLiteral != nil {
		return *it.WinterSearchLiteral
	}
	if mult, ok := it.SearchOddsMultiplier[season]; ok {
		return odds * mult
	}
	return odds
}

// HealAmount returns the HP restored when healer uses this item on target.
func (it *Item) HealAmount(targetDazed, inHospital bool, hasSkill func(string) bool) int {
	herbLore := hasSkill("herb_lore")
	medicine := hasSkill("medicine")
	if targetDazed && it.ReviveBase > 0 {
		heal := it.ReviveBase
		if medicine && inHospital {
			heal += it.ReviveHospitalMedicine
		}
		if herbLore {
			heal += it.ReviveHerbLore
		}
		return heal
	}
	heal := it.HealBase
	if herbLore {
		heal += it.HealHerbLore
	}
	if medicine && inHospital {
		heal += it.HealHospitalMedicine
	}
	return heal
}

// SacrificeSpec defines what a shrine accepts and how much favor it grants.
type SacrificeSpec struct {
	Count int
	Favor int
}

// RecoverySpec describes a building's AP/hour recovery contribution.
type RecoverySpec struct {
	Present               bool
	Amount                float64
	DazedAmount           float64 // hospital grants +1 when dazed
	MedicineAmount        float64 // hospital grants +1 with medicine skill
	RequireAlive          bool
	RequireInterior       bool
	CheckOccupancy        bool
	RequireSameSettlement bool
	ForceMinimum          bool // wall and gate force minimum 1 AP/hr recovery
	BrokenZeroOccupancy   bool // guardstand.coffee references undefined MAX_OCCUPANCY
}

// BuildingEnterCostKind classifies custom building movement cost overrides.
type BuildingEnterCostKind int

const (
	BuildingEnterCostNone       BuildingEnterCostKind = iota
	BuildingEnterCostFixedOne                         // cave, ruins
	BuildingEnterCostTrail                            // -0.5 if leaving a trail, else 0
	BuildingEnterCostWall                             // 4 from wall/gate/guardstand, else 49
	BuildingEnterCostGate                             // 4 if same settlement or from wall/gate/guardstand, else 49
	BuildingEnterCostGuardstand                       // 0 if same x,y (enter/exit), else 4
)

// Building is a constructible or world structure definition.
// Coffee: data/buildings/*.coffee
type Building struct {
	ID            string
	Name          string
	Size          string // "tiny", "small", "large"
	HP            int
	HPMax         int // defaults to HP when 0
	Exterior      string
	Interior      string
	Upgrade       bool
	UpgradeableTo []string
	Invulnerable  bool
	MaxOccupancy  int
	Actions       []string
	Tags          []string

	// Dynamic behavior flags.
	IsField                bool // field.coffee dynamic actions/exterior by season & hp
	BuildSpringOnly        bool
	BuildMaxOveruse        int
	BuildRedirectsToSettle bool // totem.coffee build_handler redirects to /game/settle

	Recovery  RecoverySpec
	EnterCost BuildingEnterCostKind
	Sacrifice map[string]SacrificeSpec

	Build  *Recipe
	Repair *Recipe

	BuiltText           string
	HPLabel             string // e.g. "Intensity" for campfire
	RepairButton        string // e.g. "Add Fuel" for campfire
	RepairSuccessYou    string
	RepairSuccessNearby string
}

// MaxHP returns HPMax if explicitly set, otherwise HP.
func (b *Building) MaxHP() int {
	if b.HPMax > 0 {
		return b.HPMax
	}
	return b.HP
}

// HasTag reports whether the building carries tag.
func (b *Building) HasTag(tag string) bool {
	for _, t := range b.Tags {
		if t == tag {
			return true
		}
	}
	return false
}

// CreatureReactionKind is how a creature responds when attacked.
type CreatureReactionKind int

const (
	ReactionNone CreatureReactionKind = iota
	ReactionFlee
	ReactionCounterAttack
)

// CreatureReaction is one cumulative roll threshold in a creature's attacked() handler.
type CreatureReaction struct {
	Threshold float64 // triggered if roll < Threshold (evaluated in slice order)
	Kind      CreatureReactionKind
	Accuracy  float64
	Damage    int
}

// Creature is a wildlife definition.
// Coffee: data/creatures/*.coffee
type Creature struct {
	ID          string
	Name        string
	Plural      string
	HP          int
	Immobile    bool // beehive.coffee
	HabitatTags []string
	Reactions   []CreatureReaction
	Loot        map[string]int
	ButcherLoot map[string]int
}

// React evaluates the creature's reaction to an attack given roll in [0, 1).
func (c *Creature) React(roll float64) CreatureReaction {
	for _, r := range c.Reactions {
		if roll < r.Threshold {
			return r
		}
	}
	return CreatureReaction{Kind: ReactionNone}
}

// IsHabitable reports whether the creature can live on / move onto a terrain with tags.
func (c *Creature) IsHabitable(terrainTags []string) bool {
	for _, h := range c.HabitatTags {
		for _, t := range terrainTags {
			if t == h {
				return true
			}
		}
	}
	return false
}

// TerrainCostKind classifies terrain movement cost formulas.
type TerrainCostKind int

const (
	TerrainCostDefault    TerrainCostKind = iota // no override (base cost)
	TerrainCostFixed                             // FixedCost
	TerrainCostSkill                             // SkillCost if has CostSkill, else NormalCost (ImpassableWithoutSkill => impassable)
	TerrainCostFloodplain                        // 4 in Spring, 1 otherwise
	TerrainCostHill                              // 0 if from_alt >= alt; 1 if mountaineering; else (alt-from_alt)*2 - 1
	TerrainCostCliff                             // 0 if alt >= self.alt; 7 if mountaineering; else impassable (both enter & exit)
)

// TerrainCostSpec captures a terrain's cost_to_enter / cost_to_exit logic.
type TerrainCostSpec struct {
	Kind                   TerrainCostKind
	FixedCost              float64
	CostSkill              string
	SkillCost              float64
	NormalCost             float64
	ImpassableWithoutSkill bool
}

// Terrain is a map tile terrain definition (including _interior_* and _exterior_*).
// Coffee: data/terrains/*.coffee
type Terrain struct {
	ID            string
	Style         string
	SeasonStyle   map[Season]string // e.g., floodplain (Spring->rapids), _exterior_field (Summer->field_s, Autumn->field_a)
	Hidden        bool
	Blocked       bool
	BlockSpawning bool
	NoSeason      bool
	Altitude      int
	Tags          []string
	Buildable     []string
	Actions       []string

	DefaultDescription string
	Descriptions       map[Season]string
	WateredSuffix      bool // _exterior_field appends watered notice

	Recovery float64
	Cost     TerrainCostSpec

	SearchOdds          map[string]float64
	SearchNoDiminishing bool // lake_shore.coffee returns raw odds without define_loot_table
	DigOdds             map[string]float64
	GrowTarget          string
	GrowOdds            map[Season]float64
	ShrinkTarget        string
}

// HasTag reports whether the terrain carries tag.
func (t *Terrain) HasTag(tag string) bool {
	for _, tg := range t.Tags {
		if tg == tag {
			return true
		}
	}
	return false
}

// CanBuildSize reports whether a building of the given size can be built here.
func (t *Terrain) CanBuildSize(size string) bool {
	for _, s := range t.Buildable {
		if s == size {
			return true
		}
	}
	return false
}

// StyleFor returns the CSS tile style suffix for the given season.
func (t *Terrain) StyleFor(season Season) string {
	if s, ok := t.SeasonStyle[season]; ok {
		return s
	}
	return t.Style
}

// Describe returns the terrain description for the given season and watered state.
func (t *Terrain) Describe(season Season, watered bool) string {
	desc := t.DefaultDescription
	if s, ok := t.Descriptions[season]; ok {
		desc = s
	}
	if t.WateredSuffix && watered {
		desc += " The field appears to have been freshly watered."
	}
	return desc
}

// MapTile is one row parsed from an embedded TSV world map backup.
type MapTile struct {
	X       int
	Y       int
	Region  string // empty if "no-region"
	Terrain string
}

// Data holds all validated static game data. Treat as read-only after Load.
type Data struct {
	Badges    map[string]*Badge
	Buildings map[string]*Building
	Creatures map[string]*Creature
	Items     map[string]*Item
	Regions   map[string]*Region
	Skills    map[string]*Skill
	Terrains  map[string]*Terrain

	// Ordered ID slices for deterministic iteration.
	BadgeIDs    []string
	BuildingIDs []string
	CreatureIDs []string
	ItemIDs     []string
	RegionIDs   []string
	SkillIDs    []string
	TerrainIDs  []string

	// SkillTrees maps tree ID ("wanderer", "herbalist", "crafter", "warrior") to its tree.
	SkillTrees     map[string]*SkillTree
	SkillTreeOrder []string
	// SkillNodes maps skill ID to its node in the skill tree.
	SkillNodes map[string]*SkillNode
}
