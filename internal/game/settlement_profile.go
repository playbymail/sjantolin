// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"errors"
	"strings"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

// SettlementMemberView is one active member entry on GET /settlements/{slug}.
type SettlementMemberView struct {
	CharacterID int
	Name        string
	Slug        string
	Joined      time.Time
	Provisional bool
	VotingForID int
	IsLeader    bool
	Votes       int
}

// SettlementView holds the read-only state needed to render GET /settlements/{slug}.
//
// Coffee: apps/website/routes/settlement.coffee
type SettlementView struct {
	Settlement *store.Settlement
	Region     *data.Region
	Founder    *store.Character
	Leader     *store.Character
	Destroyer  *store.Character
	Members    []SettlementMemberView
	Messages   []GameMessage
}

// UpdateSettlementProfileRequest carries editable fields for POST /settlements/{slug}.
//
// Coffee: commands/update_settlement_profile.coffee
type UpdateSettlementProfileRequest struct {
	Name             string
	Description      string
	ImageURL         string
	Motto            string
	LeaderTitle      string
	MemberTitle      string
	ProvisionalTitle string
	WebsiteURL       string
	Open             bool
}

// LoadSettlementView loads a settlement's public overview, filtered active
// member list with vote tallies, and optional developer chat log.
//
// Coffee: apps/website/routes/settlement.coffee
func LoadSettlementView(tx *store.Tx, d *data.Data, now time.Time, slug string, includeChat bool) (*SettlementView, error) {
	now = now.UTC()
	s, err := tx.SettlementBySlug(slug)
	if err != nil {
		return nil, err
	}

	var region *data.Region
	if s.Region != "" {
		region = d.Regions[s.Region]
	}

	loadOptChar := func(id int) (*store.Character, error) {
		if id == 0 {
			return nil, nil
		}
		c, err := tx.CharacterByID(id)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, nil
			}
			return nil, err
		}
		return c, nil
	}

	founder, err := loadOptChar(s.FounderID)
	if err != nil {
		return nil, err
	}
	leader, err := loadOptChar(s.LeaderID)
	if err != nil {
		return nil, err
	}
	destroyer, err := loadOptChar(s.DestroyerID)
	if err != nil {
		return nil, err
	}

	allMembers, err := tx.SettlementMembers(s.ID)
	if err != nil {
		return nil, err
	}
	activeChars, err := tx.ActiveSettlementMembers(s.ID, ActivePlayerCutoff(now))
	if err != nil {
		return nil, err
	}
	activeSet := make(map[int]bool, len(activeChars))
	for _, ac := range activeChars {
		activeSet[ac.ID] = true
	}

	var filtered []store.SettlementMember
	for _, m := range allMembers {
		if m.CharacterID == s.LeaderID || activeSet[m.CharacterID] {
			filtered = append(filtered, m)
		}
	}

	voteCounts := make(map[int]int, len(filtered))
	for _, m := range filtered {
		if m.VotingForID != 0 {
			voteCounts[m.VotingForID]++
		}
	}

	members := make([]SettlementMemberView, len(filtered))
	for i, m := range filtered {
		members[i] = SettlementMemberView{
			CharacterID: m.CharacterID,
			Name:        m.Name,
			Slug:        m.Slug,
			Joined:      m.Joined,
			Provisional: m.Provisional,
			VotingForID: m.VotingForID,
			IsLeader:    s.LeaderID != 0 && s.LeaderID == m.CharacterID,
			Votes:       voteCounts[m.CharacterID],
		}
	}

	var msgs []GameMessage
	if includeChat {
		rawMsgs, err := tx.SettlementChatMessages(s.ID, 0, 10)
		if err != nil {
			return nil, err
		}
		msgs = make([]GameMessage, len(rawMsgs))
		for i, m := range rawMsgs {
			payload, err := DecodeMessagePayload(m.PayloadJSON)
			if err != nil {
				payload = MessagePayload{}
			}
			msgs[i] = GameMessage{Raw: m, Payload: payload}
		}
	}

	return &SettlementView{
		Settlement: s,
		Region:     region,
		Founder:    founder,
		Leader:     leader,
		Destroyer:  destroyer,
		Members:    members,
		Messages:   msgs,
	}, nil
}

// UpdateSettlementProfile validates and saves edits to a settlement's profile.
//
// Coffee: commands/update_settlement_profile.coffee
// Coffee: apps/website/routes/settlement.coffee
func UpdateSettlementProfile(tx *store.Tx, settlementID int, req UpdateSettlementProfileRequest) error {
	name := strings.TrimSpace(req.Name)
	if !settlementNameRe.MatchString(name) {
		return userError("Invalid Name")
	}
	if len(name) < 2 {
		return userError("Settlement name not long enough.")
	}
	if len(name) > 32 {
		return userError("Settlement name too long.")
	}
	imageURL, err := ValidateHTTPURL(req.ImageURL)
	if err != nil {
		return err
	}
	if len(imageURL) > 100 {
		return userError("Image URL too long.")
	}
	if tooLong(req.Description, MaxSettlementDescriptionLength) {
		return userError("Description too long.")
	}
	if len(req.Motto) > 100 {
		return userError("Motto too long.")
	}
	if len(req.LeaderTitle) > 24 {
		return userError("Leader Title too long.")
	}
	if len(req.MemberTitle) > 24 {
		return userError("Member Title too long.")
	}
	if len(req.ProvisionalTitle) > 24 {
		return userError("Provisional Member Title too long.")
	}
	websiteURL, err := ValidateHTTPURL(req.WebsiteURL)
	if err != nil {
		return err
	}
	if len(websiteURL) > 100 {
		return userError("Website URL too long.")
	}

	err = tx.UpdateSettlementProfile(settlementID, store.SettlementProfileUpdate{
		Name:             name,
		Description:      req.Description,
		ImageURL:         imageURL,
		Motto:            req.Motto,
		LeaderTitle:      req.LeaderTitle,
		MemberTitle:      req.MemberTitle,
		ProvisionalTitle: req.ProvisionalTitle,
		WebsiteURL:       websiteURL,
		Open:             req.Open,
	})
	if errors.Is(err, store.ErrNameTaken) {
		return userError("A settlement with that name already exists.")
	}
	return err
}

// VoteForMember casts voterID's leadership vote for targetID inside settlementID.
//
// Coffee: commands/vote_for.coffee
// Coffee: apps/website/routes/settlement.coffee
func VoteForMember(tx *store.Tx, now time.Time, rng *Rand, settlementID, voterID, targetID int) error {
	now = now.UTC()
	s, err := tx.SettlementByID(settlementID)
	if err != nil {
		return err
	}
	if s.Destroyed != nil {
		return userError("That settlement has been destroyed.")
	}
	voter, err := tx.CharacterByID(voterID)
	if err != nil {
		return err
	}
	if voter.SettlementID != s.ID {
		return userError("You aren't a member of a settlement.")
	}
	if voter.SettlementProvisional {
		return userError("Provisional members cannot vote.")
	}
	target, err := tx.CharacterByID(targetID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return userError("Invalid Target")
		}
		return err
	}
	if target.SettlementID != s.ID {
		return userError("You cannot vote for a candidate that isn't a member of your settlement.")
	}
	if target.SettlementProvisional {
		return userError("You cannot vote for a provisional member.")
	}
	if err := tx.VoteFor(s.ID, voter.ID, target.ID); err != nil {
		return err
	}
	return SendMessage(tx, rng, now, "changed_vote", voter, voter.ID, "", "", MessagePayload{
		VotingForID:   target.ID,
		VotingForName: target.Name,
		VotingForSlug: target.Slug,
	})
}

// EvictMember removes a provisional member from settlementID by the leader.
//
// Coffee: commands/evict.coffee
// Coffee: apps/website/routes/settlement.coffee
func EvictMember(tx *store.Tx, now time.Time, rng *Rand, settlementID, leaderID, targetID int) error {
	now = now.UTC()
	s, err := tx.SettlementByID(settlementID)
	if err != nil {
		return err
	}
	if s.Destroyed != nil {
		return userError("That settlement has been destroyed.")
	}
	if s.LeaderID == 0 || s.LeaderID != leaderID {
		return userError("Unauthorized")
	}
	leader, err := tx.CharacterByID(leaderID)
	if err != nil {
		return err
	}
	target, err := tx.CharacterByID(targetID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return userError("Invalid Target")
		}
		return err
	}
	if target.SettlementID != s.ID || !target.SettlementProvisional {
		return userError("Invalid Target")
	}
	if err := tx.LeaveSettlement(s.ID, target.ID); err != nil {
		return err
	}
	payload := MessagePayload{
		TargetID:       target.ID,
		TargetName:     target.Name,
		TargetSlug:     target.Slug,
		SettlementID:   s.ID,
		SettlementName: s.Name,
		SettlementSlug: s.Slug,
	}
	if err := SendMessage(tx, rng, now, "evicted", leader, target.ID, "", "", payload); err != nil {
		return err
	}
	return SendMessageSettlement(tx, rng, now, "evicted_settlement", leader, s.ID, []int{target.ID}, "", "", payload)
}

// PromoteMember promotes a provisional member to full membership in settlementID.
//
// Coffee: commands/promote.coffee
// Coffee: apps/website/routes/settlement.coffee
func PromoteMember(tx *store.Tx, now time.Time, rng *Rand, settlementID, leaderID, targetID int) error {
	now = now.UTC()
	s, err := tx.SettlementByID(settlementID)
	if err != nil {
		return err
	}
	if s.Destroyed != nil {
		return userError("That settlement has been destroyed.")
	}
	if s.LeaderID == 0 || s.LeaderID != leaderID {
		return userError("Unauthorized")
	}
	target, err := tx.CharacterByID(targetID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return userError("Invalid Target")
		}
		return err
	}
	if target.SettlementID != s.ID || !target.SettlementProvisional {
		return userError("Invalid Target")
	}
	if err := tx.PromoteMember(s.ID, target.ID); err != nil {
		return err
	}
	return SendMessageSettlement(tx, rng, now, "nonprovisional", target, s.ID, nil, "", "", MessagePayload{
		SettlementID:   s.ID,
		SettlementName: s.Name,
		SettlementSlug: s.Slug,
	})
}

// LeaveSettlement voluntarily removes charID from settlementID and notifies the
// leaver and remaining members.
//
// Coffee: commands/leave_settlement.coffee
// Coffee: apps/website/routes/settlement.coffee
func LeaveSettlement(tx *store.Tx, now time.Time, rng *Rand, settlementID, charID int) error {
	now = now.UTC()
	s, err := tx.SettlementByID(settlementID)
	if err != nil {
		return err
	}
	if s.Destroyed != nil {
		return userError("That settlement has been destroyed.")
	}
	char, err := tx.CharacterByID(charID)
	if err != nil {
		return err
	}
	if char.SettlementID != s.ID {
		return userError("Unauthorized")
	}
	wasLeader := s.LeaderID == char.ID
	if err := tx.LeaveSettlement(s.ID, char.ID); err != nil {
		return err
	}
	if err := SendMessage(tx, rng, now, "left", char, char.ID, "", "", MessagePayload{
		SettlementID:   s.ID,
		SettlementName: s.Name,
		SettlementSlug: s.Slug,
	}); err != nil {
		return err
	}
	return SendMessageSettlement(tx, rng, now, "left_nearby", char, s.ID, []int{char.ID}, "", "", MessagePayload{
		SettlementID:   s.ID,
		SettlementName: s.Name,
		SettlementSlug: s.Slug,
		Leader:         wasLeader,
	})
}
