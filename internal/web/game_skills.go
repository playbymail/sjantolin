// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"math"
	"net/http"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
)

type skillNodeView struct {
	ID          string
	Name        string
	Description string
	Rank        int
	Bought      bool
	Buyable     bool
	Sellable    bool
	CanAfford   bool
	AtSkillCap  bool
	ParentName  string
	Children    []skillNodeView
}

type skillBranchView struct {
	ID           string
	Name         string
	DisplayLevel int
	XP           int
	NextCost     int
	XPPct        int
	Roots        []skillNodeView
}

type skillsPageData struct {
	gameLayoutData
	SkillsLearned int
	MaximumSkills int
	SkillsPct     int
	AtSkillCap    bool
	ErrorMessage  string
	Branches      []skillBranchView
}

func buildSkillNodeView(node *data.SkillNode, skillSet map[string]bool, buyCost, availXP, rank int, buyable, atCap bool, parentName string) skillNodeView {
	bought := skillSet[node.ID]
	sellable := true
	for _, ch := range node.Children {
		if skillSet[ch.ID] {
			sellable = false
			break
		}
	}
	children := make([]skillNodeView, len(node.Children))
	for i, ch := range node.Children {
		children[i] = buildSkillNodeView(ch, skillSet, buyCost, availXP, rank+1, bought, atCap, node.Skill.Name)
	}
	return skillNodeView{
		ID:          node.ID,
		Name:        node.Skill.Name,
		Description: node.Skill.Description,
		Rank:        rank,
		Bought:      bought,
		Buyable:     buyable,
		Sellable:    sellable,
		CanAfford:   buyCost <= availXP,
		AtSkillCap:  atCap,
		ParentName:  parentName,
		Children:    children,
	}
}

// handleSkillsGet renders the 4-tree skill browser (GET /game/skills).
//
// Coffee: apps/game/routes/skills.coffee
func (s *server) handleSkillsGet(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireGamePlayer(w, r)
	if !ok {
		return
	}

	var sv *game.SkillsPageView
	err := s.store.View(r.Context(), func(tx *store.Tx) error {
		var err error
		sv, err = game.LoadSkillsView(tx, v.Character.ID)
		return err
	})
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	char := sv.Character
	learned := len(sv.Skills)
	atCap := learned >= sv.MaximumSkills
	skillsPct := int(math.Floor(float64(learned) / float64(sv.MaximumSkills) * 100))
	if skillsPct > 100 {
		skillsPct = 100
	}

	branches := make([]skillBranchView, 0, len(s.data.SkillTreeOrder))
	for _, treeID := range s.data.SkillTreeOrder {
		tree := s.data.SkillTrees[treeID]
		var level, xp int
		switch treeID {
		case "wanderer":
			level, xp = char.LevelWanderer, char.XPWanderer
		case "herbalist":
			level, xp = char.LevelHerbalist, char.XPHerbalist
		case "crafter":
			level, xp = char.LevelCrafter, char.XPCrafter
		case "warrior":
			level, xp = char.LevelWarrior, char.XPWarrior
		}
		cost := (level + 2) * 30
		pct := int(math.Floor(float64(xp) / float64(cost) * 100))
		if pct > 100 {
			pct = 100
		}
		roots := make([]skillNodeView, len(tree.Skills))
		for i, root := range tree.Skills {
			roots[i] = buildSkillNodeView(root, sv.SkillSet, cost, xp, 0, true, atCap, "")
		}
		branches = append(branches, skillBranchView{
			ID:           tree.ID,
			Name:         tree.Name,
			DisplayLevel: level + 1,
			XP:           xp,
			NextCost:     cost,
			XPPct:        pct,
			Roots:        roots,
		})
	}

	vm := skillsPageData{
		gameLayoutData: gameLayoutData{
			Nav:                 "skills",
			DisplayName:         s.navbarDisplayName(char, sv.CharacterSettlement),
			IsDeveloper:         v.Session != nil && v.Session.Developer,
			Character:           char,
			CharacterSettlement: sv.CharacterSettlement,
		},
		SkillsLearned: learned,
		MaximumSkills: sv.MaximumSkills,
		SkillsPct:     skillsPct,
		AtSkillCap:    atCap,
		ErrorMessage:  r.URL.Query().Get("error"),
		Branches:      branches,
	}
	s.templates.renderGame(w, "skills.html", vm)
}

// handleSkillBuy learns a skill (POST /game/skills/buy/{skill_id}).
//
// Coffee: apps/game/routes/skills.coffee
func (s *server) handleSkillBuy(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireGamePlayer(w, r)
	if !ok {
		return
	}
	skillID := r.PathValue("skill_id")
	now := s.clock().UTC()
	err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		return game.BuySkill(tx, s.data, now, s.rng, v.Character.ID, skillID)
	})
	if err != nil {
		if msg, isUser := game.AsUserError(err); isUser {
			redirectWithError(w, r, "/game/skills", msg)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/game/skills", http.StatusSeeOther)
}

// handleSkillSell unlearns a leaf skill (POST /game/skills/sell/{skill_id}).
//
// Coffee: apps/game/routes/skills.coffee
func (s *server) handleSkillSell(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireGamePlayer(w, r)
	if !ok {
		return
	}
	skillID := r.PathValue("skill_id")
	now := s.clock().UTC()
	err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		return game.SellSkill(tx, s.data, now, s.rng, v.Character.ID, skillID)
	})
	if err != nil {
		if msg, isUser := game.AsUserError(err); isUser {
			redirectWithError(w, r, "/game/skills", msg)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/game/skills", http.StatusSeeOther)
}
