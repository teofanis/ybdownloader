# Marketing site

Static Astro site at `apps/web`. Built in CI, served from Cloudflare Pages. No server at runtime.

Live site: [ybdownload.pages.dev](https://ybdownload.pages.dev)

## How it works

```mermaid
flowchart TB
  subgraph build [Build]
    GH[GitHub API] --> Astro[Astro build]
    Astro --> HTML[HTML + fallbacks]
    Astro --> Assets[hashed /_astro/*]
    GH --> LiveJSON[live.json]
  end

  subgraph cdn [Cloudflare CDN]
    HTML --> CacheHTML[HTML + SWR]
    Assets --> CacheAssets[immutable]
    LiveJSON --> CacheLive[live.json + SWR]
  end

  subgraph browser [Browser]
    CacheHTML --> Paint[first paint]
    Paint --> Idle[idle: live.json + GitHub star count]
    Idle --> Patch[patch stars + version]
  end
```

Most content is baked into HTML at build time (GitHub Releases API). Only the star count (GitHub API) and the version badge (`live.json`) also refresh client-side, so the site stays fast between deploys without going dynamic.

## Routes

| Route                         | Built from               | Refreshes                             |
| ----------------------------- | ------------------------ | ------------------------------------- |
| `/`, `/download`              | GitHub API + static copy | Deploy; stars also in the browser     |
| `/changelog`, `/releases`     | Full release lists       | Deploy only (too big for `live.json`) |
| `/extension`, `/app`, `/docs` | Static markdown/data     | Deploy on `main`                      |

## Live values

`live.json` is generated at build (`astro:build:done`), so it only changes on deploy. It covers cached HTML that still has the previous version.

Stars come from the GitHub API in the browser. The last count is kept in `localStorage`, shown straight away, and refreshed at most every 10 minutes. `live.json` is the fallback if GitHub can't be reached.

Both are patched after paint via `data-live-*` hooks:

- `[data-live-stars]` — star badge
- `[data-live-cta="download"]` — "Download v…" buttons
- `[data-live-title="desktop"]` — download page title

HTML always has fallback values (works without JS).

## Cache headers (`public/_headers`)

Copied to `dist/` on build. Cloudflare Pages applies them on deploy — no extra dashboard config. Matching rules are joined, so specific rules go last and remove the general value with `! Cache-Control`.

```
/_astro/*   immutable, 1 year
/live.json  10 min fresh, 48h stale-while-revalidate
/*          browser 1h, CDN 24h (s-maxage), 30d stale-while-revalidate
```

## Deploys (`web.yml`)

Production: push to `main` (web paths), a release, or `workflow_dispatch`. PRs get a Cloudflare preview URL.

The desktop and extension release workflows start a web rebuild at the end, so changelog and download links stay current.

## Files worth knowing

| File                            | What                          |
| ------------------------------- | ----------------------------- |
| `src/lib/github.ts`             | Fetch releases/stars at build |
| `src/lib/generate-live-json.ts` | Write `dist/live.json`        |
| `src/lib/live-client.ts`        | Browser fetch + patch         |
| `public/_headers`               | CDN cache rules               |
| `.github/workflows/web.yml`     | CI/CD                         |

Run/build: [apps/web/README](https://github.com/teofanis/ybdownloader/blob/main/apps/web/README.md).

Releases: [[Architecture-Releases-and-CI]].
