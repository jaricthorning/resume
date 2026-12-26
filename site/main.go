// Command resume-site serves resume.jaric.dev: an HTML view of the LaTeX
// resume in github.com/jaricthorning/resume, plus the PDFs built from it.
// It follows the repo's branch, so a push to the .tex updates the site.
package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	_ "time/tzdata" // the distroless image has no zoneinfo

	"github.com/jaricthorning/resume/site/internal/source"
	"github.com/jaricthorning/resume/site/internal/texresume"
)

//go:embed web/templates/*.html
var templatesFS embed.FS

//go:embed web/static
var staticFS embed.FS

// lang is one language edition of the resume.
type lang struct {
	Code    string // en, de
	Path    string // URL prefix: "" or "/de"
	Tex     string // file in the repo
	PDF     string // committed PDF in the repo
	PDFName string // download file name
	Strings map[string]string
}

var langs = []lang{
	{
		Code: "en", Path: "", Tex: "main.tex", PDF: "jaric_thorning_resume.pdf", PDFName: "jaric_thorning_resume.pdf",
		Strings: map[string]string{"pdf": "Download PDF", "updated": "Updated", "other": "Deutsch", "title": "Resume", "desc": "Resume of"},
	},
	{
		Code: "de", Path: "/de", Tex: "main_de.tex", PDF: "jaric_thorning_lebenslauf.pdf", PDFName: "jaric_thorning_lebenslauf.pdf",
		Strings: map[string]string{"pdf": "PDF herunterladen", "updated": "Aktualisiert", "other": "English", "title": "Lebenslauf", "desc": "Lebenslauf von"},
	},
}

// site is everything rendered from one repo snapshot.
type site struct {
	sha     string
	date    time.Time
	pages   map[string][]byte // lang code -> rendered HTML
	json    map[string][]byte
	resumes map[string]*texresume.Resume
	pdfs    map[string][]byte
}

type config struct {
	listen, repo, branch, cacheDir, token, webhookSecret, siteURL, email string
	poll                                                                 time.Duration
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	cfg := config{
		listen:        env("LISTEN", ":8080"),
		repo:          env("RESUME_REPO", "jaricthorning/resume"),
		branch:        env("RESUME_BRANCH", "main"),
		cacheDir:      env("CACHE_DIR", "/data"),
		token:         os.Getenv("GITHUB_TOKEN"),
		webhookSecret: os.Getenv("WEBHOOK_SECRET"),
		siteURL:       strings.TrimRight(env("SITE_URL", "https://resume.jaric.dev"), "/"),
		email:         os.Getenv("CONTACT_EMAIL"),
	}
	var err error
	if cfg.poll, err = time.ParseDuration(env("POLL_INTERVAL", "10m")); err != nil || cfg.poll < time.Minute {
		cfg.poll = 10 * time.Minute
	}

	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck(cfg.listen))
	}

	tmpl := template.Must(template.New("").Funcs(template.FuncMap{
		"stripScheme": func(s string) string { return strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://") },
	}).ParseFS(templatesFS, "web/templates/*.html"))

	var paths []string
	for _, l := range langs {
		paths = append(paths, l.Tex, l.PDF)
	}
	gh := &source.GitHub{Repo: cfg.repo, Branch: cfg.branch, Paths: paths, Token: cfg.token, CacheDir: cfg.cacheDir}

	var cur atomic.Pointer[site]
	build := func(s *source.Snapshot) (*site, error) { return render(tmpl, cfg, s) }

	if snap, err := gh.Load(); err == nil {
		if st, err := build(snap); err == nil {
			cur.Store(st)
			slog.Info("loaded cached resume", "sha", snap.SHA)
		}
	}

	refresh := func(ctx context.Context) {
		snap, err := gh.Check(ctx)
		if err != nil {
			slog.Warn("refresh failed, keeping current version", "err", err)
			return
		}
		if snap == nil {
			return
		}
		st, err := build(snap)
		if err != nil {
			// A .tex that doesn't parse never replaces a good version.
			slog.Error("new commit did not parse, keeping current version", "sha", snap.SHA, "err", err)
			return
		}
		if err := gh.Commit(snap); err != nil {
			slog.Warn("could not cache snapshot", "err", err)
		}
		cur.Store(st)
		slog.Info("resume updated", "sha", snap.SHA)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	kick := make(chan struct{}, 1)
	go func() {
		refresh(ctx)
		t := time.NewTicker(cfg.poll)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			case <-kick:
				gh.Forget()
				time.Sleep(3 * time.Second) // let raw.githubusercontent.com catch up
			}
			refresh(ctx)
		}
	}()

	srv := &http.Server{
		Addr:              cfg.listen,
		Handler:           routes(cfg, &cur, kick),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	slog.Info("listening", "addr", cfg.listen, "repo", cfg.repo, "branch", cfg.branch)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("server", "err", err)
		os.Exit(1)
	}
}

func render(tmpl *template.Template, cfg config, s *source.Snapshot) (*site, error) {
	st := &site{sha: s.SHA, date: s.Date, pages: map[string][]byte{}, json: map[string][]byte{},
		resumes: map[string]*texresume.Resume{}, pdfs: map[string][]byte{}}
	for _, l := range langs {
		r, err := texresume.Parse(string(s.Files[l.Tex]))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", l.Tex, err)
		}
		if cfg.email != "" {
			r.Email = cfg.email
		}
		var other lang
		for _, o := range langs {
			if o.Code != l.Code {
				other = o
			}
		}
		var buf bytes.Buffer
		err = tmpl.ExecuteTemplate(&buf, "resume.html", map[string]any{
			"R": r, "L": l, "Other": other, "S": l.Strings, "SiteURL": cfg.siteURL,
			"SHA": shortSHA(s.SHA), "Updated": formatDate(s.Date, l.Code), "UpdatedISO": s.Date.Format("2006-01-02"),
			"Langs": langs,
		})
		if err != nil {
			return nil, err
		}
		st.pages[l.Code] = buf.Bytes()
		st.json[l.Code], _ = json.MarshalIndent(r, "", "  ")
		st.resumes[l.Code] = r
		st.pdfs[l.Code] = s.Files[l.PDF]
	}
	return st, nil
}

func routes(cfg config, cur *atomic.Pointer[site], kick chan struct{}) http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(staticFS, "web/static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheFor(24*time.Hour, http.FileServerFS(static))))

	ready := func(w http.ResponseWriter) *site {
		st := cur.Load()
		if st == nil {
			http.Error(w, "The resume is loading, try again in a minute.", http.StatusServiceUnavailable)
		}
		return st
	}

	for _, l := range langs {
		l := l
		page := l.Path + "/"
		if l.Path != "" {
			mux.HandleFunc("GET "+l.Path, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, page, http.StatusMovedPermanently) })
		}
		mux.HandleFunc("GET "+page+"{$}", func(w http.ResponseWriter, r *http.Request) {
			if st := ready(w); st != nil {
				serveBytes(w, r, st.sha+l.Code, "text/html; charset=utf-8", st.pages[l.Code])
			}
		})
		mux.HandleFunc("GET "+l.Path+"/resume.json", func(w http.ResponseWriter, r *http.Request) {
			if st := ready(w); st != nil {
				serveBytes(w, r, st.sha+l.Code+"j", "application/json", st.json[l.Code])
			}
		})
		mux.HandleFunc("GET /"+l.PDFName, func(w http.ResponseWriter, r *http.Request) {
			if st := ready(w); st != nil {
				w.Header().Set("Content-Disposition", `inline; filename="`+l.PDFName+`"`)
				serveBytes(w, r, st.sha+l.Code+"p", "application/pdf", st.pdfs[l.Code])
			}
		})
	}
	// Short aliases.
	mux.Handle("GET /resume.pdf", http.RedirectHandler("/"+langs[0].PDFName, http.StatusFound))
	mux.Handle("GET /lebenslauf.pdf", http.RedirectHandler("/"+langs[1].PDFName, http.StatusFound))

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		st := cur.Load()
		if st == nil {
			http.Error(w, "loading", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintf(w, "ok %s\n", shortSHA(st.sha))
	})
	mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "User-agent: *\nAllow: /\n")
	})

	// GitHub push webhook (optional): set WEBHOOK_SECRET and add a webhook
	// for https://resume.jaric.dev/hook with the same secret.
	mux.HandleFunc("POST /hook", func(w http.ResponseWriter, r *http.Request) {
		if cfg.webhookSecret == "" {
			http.NotFound(w, r)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil || !validSignature(cfg.webhookSecret, body, r.Header.Get("X-Hub-Signature-256")) {
			http.Error(w, "bad signature", http.StatusUnauthorized)
			return
		}
		select {
		case kick <- struct{}{}:
		default:
		}
		w.WriteHeader(http.StatusAccepted)
	})
	return securityHeaders(mux)
}

func validSignature(secret string, body []byte, header string) bool {
	got, ok := strings.CutPrefix(header, "sha256=")
	if !ok {
		return false
	}
	sig, err := hex.DecodeString(got)
	if err != nil {
		return false
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return hmac.Equal(sig, m.Sum(nil))
}

func serveBytes(w http.ResponseWriter, r *http.Request, etag, ctype string, b []byte) {
	if b == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("ETag", `"`+etag+`"`)
	w.Header().Set("Cache-Control", "public, max-age=300")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
}

func cacheFor(d time.Duration, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d", int(d.Seconds())))
		h.ServeHTTP(w, r)
	})
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; img-src 'self' data:; script-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'; object-src 'self'")
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		hd.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.ServeHTTP(w, r)
	})
}

func shortSHA(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

var deMonths = []string{"Jan.", "Feb.", "März", "Apr.", "Mai", "Juni", "Juli", "Aug.", "Sep.", "Okt.", "Nov.", "Dez."}

func formatDate(t time.Time, code string) string {
	if t.IsZero() {
		return ""
	}
	t = t.In(sydney())
	if code == "de" {
		return fmt.Sprintf("%d. %s %d", t.Day(), deMonths[t.Month()-1], t.Year())
	}
	return t.Format("2 Jan 2006")
}

func sydney() *time.Location {
	if loc, err := time.LoadLocation("Australia/Sydney"); err == nil {
		return loc
	}
	return time.UTC
}

// healthcheck lets the distroless image check itself (no curl there).
func healthcheck(listen string) int {
	addr := listen
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://" + addr + "/healthz")
	if err != nil || resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
