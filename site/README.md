# resume.jaric.dev

A small Go server that turns the LaTeX resume in this repo into a web page.
The `.tex` files stay the single source: the site reads the same
`\resumeSubheading`, `\resumeSubSubheading`, `\resumeItem` and
`\resumeProjectHeading` macros the PDF uses.

| Path | What |
| --- | --- |
| `/` and `/de/` | English resume and German Lebenslauf as HTML |
| `/jaric_thorning_resume.pdf`, `/jaric_thorning_lebenslauf.pdf` | the PDFs from the repo (`/resume.pdf` and `/lebenslauf.pdf` redirect here) |
| `/resume.json`, `/de/resume.json` | the parsed resume as JSON |
| `/healthz` | `ok <commit>` once loaded |
| `POST /hook` | optional GitHub push webhook |

## How updates flow

1. Edit `main.tex` / `main_de.tex` and push to `main`.
2. `.github/workflows/build-pdfs.yml` compiles both with XeLaTeX and commits
   the PDFs, so they never drift from the source.
3. The server checks the branch head every 10 minutes (or at once, if the
   webhook is set up), downloads the `.tex` and PDFs at that commit, parses
   them, and swaps the page in. A commit that doesn't parse is skipped and the
   previous version stays up. The last good copy is cached in `/data`, so the
   site comes back after a restart even if GitHub is down.

No TeX install is needed on the homelab.

Contact details: the repo's phone and email are placeholders, so the site
shows only LinkedIn and GitHub. Set `CONTACT_EMAIL` to show an email.

## Run on the homelab

```sh
git clone https://github.com/jaricthorning/resume && cd resume/site
docker compose up -d --build
curl http://localhost:8086/healthz
```

That only serves it on the LAN (port 8086). To publish `resume.jaric.dev`
without opening a port on the router, use a Cloudflare Tunnel:

1. Cloudflare dashboard → Zero Trust → Networks → Tunnels → Create tunnel
   (cloudflared), name it `homelab`, copy the token.
2. Add a public hostname: `resume.jaric.dev` → `http://resume:8080`.
3. Put `TUNNEL_TOKEN=...` in `site/.env`, then
   `docker compose --profile tunnel up -d`.

Optional instant updates: put `WEBHOOK_SECRET=<random>` in `.env`, restart,
and add a GitHub webhook (repo → Settings → Webhooks) for
`https://resume.jaric.dev/hook`, content type JSON, same secret, push events.

## Settings

| Env | Default |
| --- | --- |
| `LISTEN` | `:8080` |
| `RESUME_REPO` / `RESUME_BRANCH` | `jaricthorning/resume` / `main` |
| `POLL_INTERVAL` | `10m` (minimum 1m) |
| `CACHE_DIR` | `/data` |
| `SITE_URL` | `https://resume.jaric.dev` |
| `WEBHOOK_SECRET`, `CONTACT_EMAIL`, `GITHUB_TOKEN` | unset |

## Develop

```sh
go test ./...
CACHE_DIR=/tmp/resume LISTEN=:8080 go run .
```
