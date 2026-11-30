// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
	"golang.org/x/crypto/bcrypt"
)

// ProfileView holds the read-only state needed to render GET /profile/{slug}.
//
// Coffee: apps/website/routes/profile.coffee
type ProfileView struct {
	Character  *store.Character
	Skills     []string
	Badges     []store.BadgeGrant
	Titles     []*data.Badge
	Settlement *store.Settlement
	IsLeader   bool
	Hits       []store.Hit
}

// UpdateProfileRequest carries optional edits for POST /profile/{slug}.
// Nil pointer fields are left unchanged so separate email/password forms do not
// clear bio, image_url, or title.
//
// Coffee: commands/update_profile.coffee
// Coffee: apps/website/routes/profile.coffee
type UpdateProfileRequest struct {
	Bio        *string
	ImageURL   *string
	Title      *string
	Email      *string
	Password   *string
	BcryptCost int
	// KeepSessionTokenHash names the session making the request. A password
	// change logs the character out of every other session but keeps this one,
	// so players who change their own password stay logged in.
	KeepSessionTokenHash string
}

// ValidateHTTPURL ensures raw is either empty or an http:// / https:// URL with a host.
//
// Coffee: PORTING.md section 5.4
func ValidateHTTPURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", userError("Invalid URL.")
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" {
		return "", userError("URL must start with http:// or https://.")
	}
	if !validURLHost(u.Host) {
		return "", userError("Invalid URL host.")
	}
	return trimmed, nil
}

// validURLHost reports whether host (a URL's Host field) is a plausible
// hostname, IPv4 address, or bracketed IPv6 literal, with an optional
// numeric port.
func validURLHost(host string) bool {
	name, port := host, ""
	if strings.HasPrefix(host, "[") {
		end := strings.IndexByte(host, ']')
		if end < 0 {
			return false
		}
		literal := host[1:end]
		if !strings.Contains(literal, ":") || net.ParseIP(literal) == nil {
			return false
		}
		rest := host[end+1:]
		if rest != "" {
			if !strings.HasPrefix(rest, ":") {
				return false
			}
			port = rest[1:]
			if port == "" {
				return false
			}
		}
		return validURLPort(port)
	}
	if i := strings.LastIndexByte(host, ':'); i >= 0 {
		name, port = host[:i], host[i+1:]
		if port == "" || !validURLPort(port) {
			return false
		}
	}
	if name == "" || len(name) > 253 {
		return false
	}
	for label := range strings.SplitSeq(strings.TrimSuffix(name, "."), ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

func validURLPort(port string) bool {
	if port == "" {
		return true
	}
	if len(port) > 5 {
		return false
	}
	n, err := strconv.Atoi(port)
	return err == nil && n >= 1 && n <= 65535 && strings.Trim(port, "0123456789") == ""
}

// LoadProfileView loads a player's profile data by slug.
//
// Coffee: apps/website/routes/profile.coffee
func LoadProfileView(tx *store.Tx, d *data.Data, slug string, includeHits bool) (*ProfileView, error) {
	char, err := tx.CharacterBySlug(slug)
	if err != nil {
		return nil, err
	}
	skills, err := tx.CharacterSkills(char.ID)
	if err != nil {
		return nil, err
	}
	badges, err := tx.CharacterBadges(char.ID)
	if err != nil {
		return nil, err
	}
	var titles []*data.Badge
	for _, bg := range badges {
		if b := d.Badges[bg.BadgeID]; b != nil && b.Title != "" {
			titles = append(titles, b)
		}
	}

	var settlement *store.Settlement
	if char.SettlementID != 0 {
		s, err := tx.SettlementByID(char.SettlementID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		settlement = s
	}

	var hits []store.Hit
	if includeHits {
		hits, err = tx.HitsByCharacter(char.ID)
		if err != nil {
			return nil, err
		}
	}

	return &ProfileView{
		Character:  char,
		Skills:     skills,
		Badges:     badges,
		Titles:     titles,
		Settlement: settlement,
		IsLeader:   settlement != nil && settlement.LeaderID == char.ID,
		Hits:       hits,
	}, nil
}

// UpdateProfile applies profile, email, and/or password edits to charID.
//
// Coffee: commands/update_profile.coffee
// Coffee: apps/website/routes/profile.coffee
func UpdateProfile(tx *store.Tx, d *data.Data, charID int, req UpdateProfileRequest) error {
	char, err := tx.CharacterByID(charID)
	if err != nil {
		return err
	}

	if req.Bio != nil || req.ImageURL != nil || req.Title != nil {
		bio := char.Bio
		if req.Bio != nil {
			if tooLong(*req.Bio, MaxBioLength) {
				return userError("Bio too long.")
			}
			bio = *req.Bio
		}
		imageURL := char.ImageURL
		if req.ImageURL != nil {
			cleanURL, err := ValidateHTTPURL(*req.ImageURL)
			if err != nil {
				return err
			}
			if len(cleanURL) > 100 {
				return userError("Image URL too long.")
			}
			imageURL = cleanURL
		}
		title := char.Title
		if req.Title != nil {
			title = strings.TrimSpace(*req.Title)
			if title != "" {
				badge := d.Badges[title]
				if badge == nil || badge.Title == "" {
					return userError("Invalid Title")
				}
				badges, err := tx.CharacterBadges(char.ID)
				if err != nil {
					return err
				}
				owned := false
				for _, bg := range badges {
					if bg.BadgeID == title {
						owned = true
						break
					}
				}
				if !owned {
					return userError("Invalid Title")
				}
			}
		}
		if err := tx.UpdateCharacterProfile(char.ID, bio, imageURL, title); err != nil {
			return err
		}
	}

	if req.Email != nil {
		email := strings.TrimSpace(*req.Email)
		if email != "" {
			if !validEmailRe.MatchString(email) {
				return ErrInvalidEmail
			}
			if !strings.EqualFold(email, char.Email) {
				if err := tx.UpdateCharacterEmail(char.ID, email); err != nil {
					if errors.Is(err, store.ErrEmailTaken) {
						return ErrEmailTaken
					}
					return err
				}
			}
		}
	}

	if req.Password != nil && *req.Password != "" {
		cost := req.BcryptCost
		if cost == 0 {
			cost = bcrypt.DefaultCost
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(*req.Password), cost)
		if err != nil {
			return err
		}
		if err := tx.SetCharacterPassword(char.ID, string(hash)); err != nil {
			return err
		}
		if err := tx.DeleteCharacterSessions(char.ID, req.KeepSessionTokenHash); err != nil {
			return err
		}
	}

	return nil
}
