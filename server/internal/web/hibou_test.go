package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jbwittner/agent_beacon/server/internal/owl"
)

func TestFavicon(t *testing.T) {
	s, _, _ := setup(t)
	w := get(t, s, "GET", "127.0.0.1:7342", "/favicon.svg")
	if w.Code != http.StatusOK {
		t.Fatalf("code %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "image/svg+xml" {
		t.Errorf("Content-Type %q", ct)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "max-age=86400" {
		t.Errorf("Cache-Control %q", cc)
	}
	if w.Body.String() != string(owl.SVG()) {
		t.Errorf("corps différent du SVG du hibou")
	}
}

func TestFaviconHost(t *testing.T) {
	s, _, _ := setup(t)
	if w := get(t, s, "GET", "evil.example", "/favicon.svg"); w.Code != http.StatusMisdirectedRequest {
		t.Errorf("Host étranger : %d", w.Code)
	}
}

func TestFaviconPost(t *testing.T) {
	s, _, _ := setup(t)
	if w := get(t, s, "POST", "127.0.0.1:7342", "/favicon.svg"); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST : %d", w.Code)
	}
}

func TestPageHibou(t *testing.T) {
	s, _, _ := setup(t)
	body := get(t, s, "GET", "127.0.0.1:7342", "/").Body.String()
	for _, want := range []string{
		`<link rel="icon" type="image/svg+xml" href="/favicon.svg">`,
		`<img class="hibou" src="/favicon.svg" width="26" height="28" alt="">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page sans %s", want)
		}
	}
}
