// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"net/http"
	"sync"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/game"
)

//go:embed templates/*.html
var templateFS embed.FS

type templateSet struct {
	standalone map[string]*template.Template
	page       map[string]*template.Template
	game       map[string]*template.Template
	manage     map[string]*template.Template
}

func loadTemplates() (*templateSet, error) {
	ts := &templateSet{
		standalone: make(map[string]*template.Template),
		page:       make(map[string]*template.Template),
		game:       make(map[string]*template.Template),
		manage:     make(map[string]*template.Template),
	}

	standaloneNames := []string{
		"home.html",
		"login.html",
		"reset_password.html",
		"banned.html",
	}
	for _, name := range standaloneNames {
		t, err := template.New(name).ParseFS(templateFS, "templates/"+name)
		if err != nil {
			return nil, fmt.Errorf("parse template %s: %w", name, err)
		}
		ts.standalone[name] = t
	}

	pageNames := []string{
		"updates.html",
		"faq.html",
		"discord.html",
		"sotg.html",
		"profile.html",
		"settlement.html",
		"rankings.html",
		"ip.html",
	}
	for _, name := range pageNames {
		t, err := template.New("layout_page.html").ParseFS(
			templateFS,
			"templates/layout_page.html",
			"templates/chat_messages.html",
			"templates/"+name,
		)
		if err != nil {
			return nil, fmt.Errorf("parse page template %s: %w", name, err)
		}
		ts.page[name] = t
	}

	gameNames := []string{
		"game.html",
		"chat.html",
		"settle.html",
		"skills.html",
		"map.html",
		"terrains.html",
		"dev.html",
	}
	for _, name := range gameNames {
		t, err := template.New("layout_game.html").ParseFS(
			templateFS,
			"templates/layout_game.html",
			"templates/chat_messages.html",
			"templates/"+name,
		)
		if err != nil {
			return nil, fmt.Errorf("parse game template %s: %w", name, err)
		}
		ts.game[name] = t
	}

	manageNames := []string{
		"manage_map.html",
		"manage_allchat.html",
	}
	for _, name := range manageNames {
		t, err := template.New("layout_manage.html").ParseFS(
			templateFS,
			"templates/layout_manage.html",
			"templates/"+name,
		)
		if err != nil {
			return nil, fmt.Errorf("parse manage template %s: %w", name, err)
		}
		ts.manage[name] = t
	}

	return ts, nil
}

func (ts *templateSet) renderStandalone(w http.ResponseWriter, name string, data any) {
	t, ok := ts.standalone[name]
	if !ok {
		http.Error(w, "template not found", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, name, data); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

func (ts *templateSet) renderPage(w http.ResponseWriter, name string, data any) {
	t, ok := ts.page[name]
	if !ok {
		http.Error(w, "template not found", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout_page.html", data); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

func (ts *templateSet) renderGame(w http.ResponseWriter, name string, data any) {
	t, ok := ts.game[name]
	if !ok {
		http.Error(w, "template not found", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout_game.html", data); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

func (ts *templateSet) renderManage(w http.ResponseWriter, name string, data any) {
	t, ok := ts.manage[name]
	if !ok {
		http.Error(w, "template not found", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout_manage.html", data); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

// formatOrdinalDate formats t as "September 12th, 2017", matching moment's "MMMM Do, YYYY".
func formatOrdinalDate(t time.Time) string {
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
	return fmt.Sprintf("%s %d%s, %d", t.Month().String(), day, suffix, t.Year())
}

// formatServerTime matches home.pug's moment(server_time).format("YYYY-MM-DD HH:mm:ss [h:mm A]").
func formatServerTime(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05 [3:04 PM]")
}

var (
	chatMsgTmplOnce sync.Once
	chatMsgTmpl     *template.Template
	chatMsgTmplErr  error
)

// RenderMessageHTML renders a single game/chat message using the exact same
// chat_messages.html template that the web UI uses.
func RenderMessageHTML(d *data.Data, gm game.GameMessage, viewerID int, viewerHasTriage bool, now time.Time) (string, error) {
	chatMsgTmplOnce.Do(func() {
		chatMsgTmpl, chatMsgTmplErr = template.New("chat_messages.html").ParseFS(templateFS, "templates/chat_messages.html")
	})
	if chatMsgTmplErr != nil {
		return "", chatMsgTmplErr
	}
	mv := buildChatMessageView(d, gm, viewerID, viewerHasTriage, now)
	var buf bytes.Buffer
	err := chatMsgTmpl.ExecuteTemplate(&buf, "chat_list", struct {
		ChatOrigin string
		Messages   []chatMessageView
	}{
		ChatOrigin: "history",
		Messages:   []chatMessageView{mv},
	})
	if err != nil {
		return "", err
	}
	return buf.String(), nil
}
