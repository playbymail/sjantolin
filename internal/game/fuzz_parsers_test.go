// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"net/url"
	"strings"
	"testing"
)

func FuzzSlugify(f *testing.F) {
	for _, s := range []string{"Alice", "  Oak  Vale ", "a--b__c", "Ünïcødé", "-x-", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out := Slugify(s)
		if Slugify(out) != out {
			t.Fatalf("Slugify not idempotent: %q -> %q -> %q", s, out, Slugify(out))
		}
		for _, r := range out {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				t.Fatalf("Slugify(%q) = %q has %q", s, out, r)
			}
		}
		if strings.HasPrefix(out, "-") || strings.HasSuffix(out, "-") || strings.Contains(out, "--") {
			t.Fatalf("Slugify(%q) = %q has stray dashes", s, out)
		}
	})
}

func FuzzValidateHTTPURL(f *testing.F) {
	for _, s := range []string{"https://example.com", "javascript:alert(1)", " http://x ", "//x", "HTTP://X", "https://"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out, err := ValidateHTTPURL(s)
		if err != nil {
			if _, ok := AsUserError(err); !ok {
				t.Fatalf("ValidateHTTPURL(%q): non-user error %v", s, err)
			}
			return
		}
		if out == "" {
			if strings.TrimSpace(s) != "" {
				t.Fatalf("ValidateHTTPURL(%q) accepted as empty", s)
			}
			return
		}
		u, perr := url.Parse(out)
		if perr != nil {
			t.Fatalf("accepted %q does not reparse: %v", out, perr)
		}
		sch := strings.ToLower(u.Scheme)
		if (sch != "http" && sch != "https") || u.Host == "" {
			t.Fatalf("accepted %q: scheme %q host %q", out, u.Scheme, u.Host)
		}
		// Hosts with quotes or angle brackets are accepted (issue #7);
		// html/template escapes them, so only parseability is checked here.
	})
}

func FuzzDecodeMessagePayload(f *testing.F) {
	for _, s := range []string{"{}", "", `{"gives":{}}`, `{"shrank":true}`, "null", "[1]"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		p, err := DecodeMessagePayload(s)
		if err != nil {
			return
		}
		enc, err := EncodeMessagePayload(p)
		if err != nil {
			t.Fatalf("encode decoded %q: %v", s, err)
		}
		if _, err := DecodeMessagePayload(enc); err != nil {
			t.Fatalf("re-decode %q: %v", enc, err)
		}
	})
}
