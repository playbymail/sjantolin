// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

const (
	sessionCookieName = "sjantolin_session"
	sessionLifetime   = 30 * 24 * time.Hour
)

// viewer holds the authenticated session and character for the current request.
type viewer struct {
	Session   *store.Session
	Character *store.Character
}

// clientIP extracts the client IP address from r. Only trusts X-Forwarded-For
// and X-Real-IP when trustProxy is true.
func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first, _, _ := strings.Cut(xff, ",")
			first = strings.TrimSpace(first)
			if addr, err := netip.ParseAddr(first); err == nil {
				return addr.String()
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			if addr, err := netip.ParseAddr(xri); err == nil {
				return addr.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

func isSecureRequest(r *http.Request, trustProxy bool) bool {
	if r.TLS != nil {
		return true
	}
	if trustProxy && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
		return true
	}
	return false
}

func generateSessionToken() (raw string, hash string, err error) {
	var b [32]byte
	if _, err = rand.Read(b[:]); err != nil {
		return "", "", err
	}
	raw = base64.RawURLEncoding.EncodeToString(b[:])
	return raw, hashSessionToken(raw), nil
}

func hashSessionToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (s *server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(sessionLifetime / time.Second),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isSecureRequest(r, s.trustProxy),
	})
}

func (s *server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isSecureRequest(r, s.trustProxy),
	})
}

// loadViewer resolves the active session and character from the request cookie.
// Missing, invalid, or expired sessions return an empty viewer with nil error.
//
// Coffee: apps/shared_session.coffee, apps/website/app.coffee
func (s *server) loadViewer(ctx context.Context, r *http.Request) (viewer, error) {
	if s.store == nil {
		return viewer{}, nil
	}
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return viewer{}, nil
	}
	hash := hashSessionToken(cookie.Value)
	now := s.clock()

	var v viewer
	err = s.store.View(ctx, func(tx *store.Tx) error {
		sess, err := tx.SessionByTokenHash(hash, now)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil
			}
			return err
		}
		char, err := tx.CharacterByID(sess.CharacterID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil
			}
			return err
		}
		v.Session = sess
		v.Character = char
		return nil
	})
	return v, err
}

// trackHit records a daily IP hit for a logged-in character, skipping sessions
// where a developer is possessing another character.
//
// Coffee: apps/website/middleware/track_hits.coffee
func (s *server) trackHit(ctx context.Context, r *http.Request, v viewer) error {
	if s.store == nil || v.Session == nil || v.Session.PossessorID != 0 {
		return nil
	}
	now := s.clock().UTC()
	ip := clientIP(r, s.trustProxy)
	dateKey := now.Format("2006-01-02")
	return s.store.Update(ctx, func(tx *store.Tx) error {
		return tx.RecordHit(v.Session.CharacterID, ip, dateKey, now)
	})
}

// createSession persists a new server-side session and sets the cookie on w.
func (s *server) createSession(ctx context.Context, w http.ResponseWriter, r *http.Request, char *store.Character) error {
	raw, hash, err := generateSessionToken()
	if err != nil {
		return err
	}
	now := s.clock().UTC()
	err = s.store.Update(ctx, func(tx *store.Tx) error {
		return tx.CreateSession(store.Session{
			TokenHash:   hash,
			CharacterID: char.ID,
			Developer:   char.Developer,
			Created:     now,
			Expires:     now.Add(sessionLifetime),
		})
	})
	if err != nil {
		return err
	}
	s.setSessionCookie(w, r, raw)
	return nil
}
