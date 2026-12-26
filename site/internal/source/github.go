// Package source keeps a local copy of the resume repo's files, refreshed
// from GitHub when the branch moves, and falls back to the last good copy.
package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Snapshot is one version of the repo's files.
type Snapshot struct {
	SHA   string            `json:"sha"`
	Date  time.Time         `json:"date"`
	Files map[string][]byte `json:"-"`

	etag string
}

// GitHub fetches files from a public GitHub repo. Unauthenticated calls are
// limited to 60 an hour; a 304 from the ETag check does not count, and a
// token (GITHUB_TOKEN) lifts the limit or allows a private repo.
type GitHub struct {
	Repo     string   // owner/name
	Branch   string   // e.g. main
	Paths    []string // files to fetch, e.g. main.tex
	Token    string
	CacheDir string
	Client   *http.Client

	mu   sync.Mutex
	etag string
	snap *Snapshot
}

const maxFile = 20 << 20

// Load restores the last good snapshot from the cache dir, if any.
func (g *GitHub) Load() (*Snapshot, error) {
	if g.CacheDir == "" {
		return nil, errors.New("no cache dir")
	}
	meta, err := os.ReadFile(filepath.Join(g.CacheDir, "snapshot.json"))
	if err != nil {
		return nil, err
	}
	var s Snapshot
	if err := json.Unmarshal(meta, &s); err != nil {
		return nil, err
	}
	s.Files = map[string][]byte{}
	for _, p := range g.Paths {
		b, err := os.ReadFile(filepath.Join(g.CacheDir, "files", filepath.Base(p)))
		if err != nil {
			return nil, err
		}
		s.Files[p] = b
	}
	g.mu.Lock()
	g.snap = &s
	g.mu.Unlock()
	return &s, nil
}

// Check asks GitHub for the branch head and, if it moved, downloads the
// files at that commit. It returns nil, nil when nothing changed.
func (g *GitHub) Check(ctx context.Context) (*Snapshot, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET",
		fmt.Sprintf("https://api.github.com/repos/%s/commits/%s", g.Repo, g.Branch), nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "resume-site")
	g.auth(req)
	g.mu.Lock()
	if g.etag != "" {
		req.Header.Set("If-None-Match", g.etag)
	}
	cur := g.snap
	g.mu.Unlock()

	resp, err := g.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github commits: %s", resp.Status)
	}
	var c struct {
		SHA    string `json:"sha"`
		Commit struct {
			Committer struct {
				Date time.Time `json:"date"`
			} `json:"committer"`
		} `json:"commit"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&c); err != nil {
		return nil, err
	}
	etag := resp.Header.Get("ETag")
	if cur != nil && cur.SHA == c.SHA {
		g.mu.Lock()
		g.etag = etag
		g.mu.Unlock()
		return nil, nil
	}

	s := &Snapshot{SHA: c.SHA, Date: c.Commit.Committer.Date, Files: map[string][]byte{}, etag: etag}
	for _, p := range g.Paths {
		b, err := g.raw(ctx, c.SHA, p)
		if err != nil {
			return nil, err
		}
		s.Files[p] = b
	}
	return s, nil
}

// Commit records s as current (after the caller has checked it parses) and
// writes it to the cache dir.
func (g *GitHub) Commit(s *Snapshot) error {
	g.mu.Lock()
	g.snap = s
	g.etag = s.etag
	g.mu.Unlock()
	if g.CacheDir == "" {
		return nil
	}
	dir := filepath.Join(g.CacheDir, "files")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for p, b := range s.Files {
		if err := writeAtomic(filepath.Join(dir, filepath.Base(p)), b); err != nil {
			return err
		}
	}
	meta, _ := json.Marshal(s)
	return writeAtomic(filepath.Join(g.CacheDir, "snapshot.json"), meta)
}

// Forget clears the ETag so the next Check always asks GitHub afresh.
func (g *GitHub) Forget() {
	g.mu.Lock()
	g.etag = ""
	g.mu.Unlock()
}

func (g *GitHub) raw(ctx context.Context, sha, path string) ([]byte, error) {
	u := fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s", g.Repo, sha, strings.TrimLeft(path, "/"))
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	req.Header.Set("User-Agent", "resume-site")
	g.auth(req)
	resp, err := g.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: %s", path, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxFile))
}

func (g *GitHub) auth(r *http.Request) {
	if g.Token != "" {
		r.Header.Set("Authorization", "Bearer "+g.Token)
	}
}

func (g *GitHub) client() *http.Client {
	if g.Client != nil {
		return g.Client
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func writeAtomic(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
