package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"html/template"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jaricthorning/resume/site/internal/source"
)

func testSite(t *testing.T) (*atomic.Pointer[site], config) {
	t.Helper()
	files := map[string][]byte{}
	for _, l := range langs {
		tex, err := os.ReadFile("../" + l.Tex)
		if err != nil {
			t.Skip("repo .tex not found")
		}
		files[l.Tex] = tex
		files[l.PDF] = []byte("%PDF-1.5 test")
	}
	cfg := config{siteURL: "https://resume.jaric.dev", webhookSecret: "s3cret"}
	tmpl := template.Must(template.New("").Funcs(template.FuncMap{
		"stripScheme": func(s string) string { return strings.TrimPrefix(s, "https://") },
	}).ParseFS(templatesFS, "web/templates/*.html"))
	st, err := render(tmpl, cfg, &source.Snapshot{SHA: "abcdef0123", Date: time.Date(2026, 12, 21, 12, 51, 0, 0, time.UTC), Files: files})
	if err != nil {
		t.Fatal(err)
	}
	var cur atomic.Pointer[site]
	cur.Store(st)
	return &cur, cfg
}

func get(t *testing.T, h http.Handler, method, path string, hdr map[string]string, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestRoutes(t *testing.T) {
	cur, cfg := testSite(t)
	kick := make(chan struct{}, 1)
	h := routes(cfg, cur, kick)

	if w := get(t, h, "GET", "/", nil, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "<h2>Experience</h2>") || !strings.Contains(w.Body.String(), "21 Dec 2026") {
		t.Fatalf("/ = %d", w.Code)
	}
	if w := get(t, h, "GET", "/de/", nil, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `lang="de"`) || !strings.Contains(w.Body.String(), "21. Dez. 2026") {
		t.Fatalf("/de/ = %d", w.Code)
	}
	if w := get(t, h, "GET", "/de", nil, ""); w.Code != http.StatusMovedPermanently {
		t.Fatalf("/de = %d", w.Code)
	}
	if w := get(t, h, "GET", "/jaric_thorning_lebenslauf.pdf", nil, ""); w.Code != 200 || w.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("pdf = %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	if w := get(t, h, "GET", "/nope", nil, ""); w.Code != 404 {
		t.Fatalf("/nope = %d", w.Code)
	}
	if w := get(t, h, "POST", "/hook", map[string]string{"X-Hub-Signature-256": "sha256=00"}, "{}"); w.Code != 401 {
		t.Fatalf("bad hook = %d", w.Code)
	}
	m := hmac.New(sha256.New, []byte("s3cret"))
	m.Write([]byte("{}"))
	sig := "sha256=" + hex.EncodeToString(m.Sum(nil))
	if w := get(t, h, "POST", "/hook", map[string]string{"X-Hub-Signature-256": sig}, "{}"); w.Code != 202 {
		t.Fatalf("good hook = %d", w.Code)
	}
	select {
	case <-kick:
	default:
		t.Fatal("hook did not trigger a refresh")
	}
}
