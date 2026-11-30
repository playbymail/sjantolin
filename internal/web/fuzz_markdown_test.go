// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"html"
	"regexp"
	"strings"
	"testing"
)

var (
	fuzzDangerousTag  = regexp.MustCompile(`(?i)<\s*/?\s*(script|iframe|object|embed|style|svg|img[^>]*\son\w+|form|input|meta|link|base)\b`)
	fuzzEventAttr     = regexp.MustCompile(`(?i)<[a-z][^>]*\son[a-z]+\s*=`)
	fuzzDangerousHref = regexp.MustCompile(`(?i)(href|src)\s*=\s*"([^"]*)"`)
)

func FuzzRenderMarkdown(f *testing.F) {
	for _, s := range []string{
		"<script>alert(1)</script>", "[x](javascript:alert(1))", "![x](data:text/html,hi)",
		"<img src=x onerror=alert(1)>", "[x](JaVaScRiPt:alert(1))", "[x](java\tscript:1)",
		"| a | b |\n|---|---|\n| <b>c</b> | d |", "~~x~~ www.example.com", "[x](&#106;avascript:1)",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		out, err := RenderMarkdown(src)
		if err != nil {
			return
		}
		s := string(out)
		if m := fuzzDangerousTag.FindString(s); m != "" {
			t.Fatalf("RenderMarkdown(%q) emitted %q in %q", src, m, s)
		}
		if m := fuzzEventAttr.FindString(s); m != "" {
			t.Fatalf("RenderMarkdown(%q) emitted event attribute %q in %q", src, m, s)
		}
		for _, m := range fuzzDangerousHref.FindAllStringSubmatch(s, -1) {
			v := strings.ToLower(html.UnescapeString(m[2]))
			v = strings.Map(func(r rune) rune {
				if r <= ' ' {
					return -1
				}
				return r
			}, v)
			for _, bad := range []string{"javascript:", "vbscript:", "data:text", "file:"} {
				if strings.HasPrefix(v, bad) {
					t.Fatalf("RenderMarkdown(%q) emitted %s=%q in %q", src, m[1], m[2], s)
				}
			}
		}
	})
}
