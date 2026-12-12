package rpc

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// segment is how the frontend router (Mithril 2) matches a route parameter.
var segment = `([^/]+)`
var templateRoute = regexp.MustCompile(`^http://127\.0\.0\.1:7123/#!/extern-print/template/` + segment + `/` + segment + `/` + segment + `$`)
var generatorRoute = regexp.MustCompile(`^http://127\.0\.0\.1:7123/#!/extern-print/generator/` + segment + `/` + segment + `$`)

var utf8Samples = []string{
	"Recharge 5–6", // en dash: printed as "5â€“6" before the fix
	"Größe, Übermaß, Ärger, Öl, Straße",         // German umlauts and sharp s
	"Café, naïve, façade, señor, Ångström",      // accented Latin
	"„Zitat“ «guillemets» ‘single’ — … • ½ × ±", // Unicode punctuation and symbols
	"Δράκων, Дракон, ドラゴン, 龍, تنين, דרקון",      // Greek, Cyrillic, Japanese, Chinese, Arabic, Hebrew
	"🐉 d20 🎲",              // outside the BMP
	"Why? <b>bold</b> a>b", // ASCII whose standard base64 contains "/" and "+"
	"plain ASCII text",     // unchanged behaviour for ASCII
}

func TestRouteParamIsURLSafeAndRoundTrips(t *testing.T) {
	for _, s := range utf8Samples {
		data, _ := json.Marshal(map[string]string{"name": s})
		enc := routeParam(data)
		if strings.ContainsAny(enc, "/+=") {
			t.Errorf("%q: encoding %q contains characters that are unsafe in a route segment", s, enc)
		}
		dec, err := base64.RawURLEncoding.DecodeString(enc)
		if err != nil || string(dec) != string(data) {
			t.Errorf("%q: round trip failed: %v", s, err)
		}
	}
}

func TestExternURLsMatchFrontendRoutes(t *testing.T) {
	ids := []string{"tmpl:BigJk+monsters", "tmpl:Müller+größe", "tmpl:odd/author+50%", "gen:BigJk+dungeon-card"}
	for _, id := range ids {
		for _, s := range utf8Samples {
			entry, _ := json.Marshal(map[string]any{"id": s, "name": s, "data": map[string]string{"desc": s}})
			config, _ := json.Marshal(map[string]string{"title": s})

			u := externTemplateURL(id, entry, config)
			m := templateRoute.FindStringSubmatch(u)
			if m == nil {
				t.Fatalf("template URL does not match the frontend route: %s", u)
			}
			if got, _ := url.PathUnescape(m[1]); got != id {
				t.Errorf("id %q came back as %q", id, got)
			}
			if got, _ := base64.RawURLEncoding.DecodeString(m[2]); string(got) != string(entry) {
				t.Errorf("entry for %q did not round trip", s)
			}
			if got, _ := base64.RawURLEncoding.DecodeString(m[3]); string(got) != string(config) {
				t.Errorf("config for %q did not round trip", s)
			}

			g := externGeneratorURL(id, config)
			if gm := generatorRoute.FindStringSubmatch(g); gm == nil {
				t.Fatalf("generator URL does not match the frontend route: %s", g)
			}
		}
	}
}
