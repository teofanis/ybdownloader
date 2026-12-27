import { site } from "../data/site";
import { REPO_API_URL } from "./github";
import {
  isStarCount,
  patchStars,
  patchVersion,
  type LiveData,
} from "./live-data";

const CACHE_KEY = "ybdownload:stars";
const REQUEST_TIMEOUT_MS = 8_000;
/** GitHub allows 60 anonymous requests per hour per IP, so don't ask on every page view. */
const FRESH_MS = 10 * 60 * 1_000;
/** Beyond this, the count built into the page is likely to be newer. */
const MAX_STALE_MS = 24 * 60 * 60 * 1_000;

interface CachedStars {
  stars: number;
  fetchedAt: number;
}

function readCachedStars(): (CachedStars & { age: number }) | null {
  try {
    const cached = JSON.parse(
      localStorage.getItem(CACHE_KEY) ?? "null"
    ) as CachedStars | null;
    if (!cached || !isStarCount(cached.stars)) return null;

    const age = Date.now() - cached.fetchedAt;
    return age >= 0 && age < MAX_STALE_MS ? { ...cached, age } : null;
  } catch {
    return null;
  }
}

function writeCachedStars(stars: number): void {
  try {
    const cached: CachedStars = { stars, fetchedAt: Date.now() };
    localStorage.setItem(CACHE_KEY, JSON.stringify(cached));
  } catch {
    // Storage can be full or blocked; the count still updates without it.
  }
}

async function fetchJson<T>(url: string): Promise<T | null> {
  try {
    const response = await fetch(url, {
      priority: "low",
      signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS),
    });
    return response.ok ? ((await response.json()) as T) : null;
  } catch {
    return null;
  }
}

/** Shows the last known count straight away, then replaces it with GitHub's current one. */
async function refreshStars(live: Promise<LiveData | null>): Promise<void> {
  const cached = readCachedStars();
  if (cached) {
    patchStars(document, cached.stars, site.name);
    if (cached.age < FRESH_MS) return;
  }

  const repo = await fetchJson<{ stargazers_count: number }>(REPO_API_URL);
  if (isStarCount(repo?.stargazers_count)) {
    writeCachedStars(repo.stargazers_count);
    patchStars(document, repo.stargazers_count, site.name);
    return;
  }

  // GitHub is unreachable or rate limited: use the count from the last deploy.
  const deployed = (await live)?.stars;
  if (!cached && isStarCount(deployed)) {
    patchStars(document, deployed, site.name);
  }
}

async function refreshVersion(live: Promise<LiveData | null>): Promise<void> {
  const version = (await live)?.version;
  if (typeof version === "string") patchVersion(document, version);
}

export async function refreshLiveData(): Promise<void> {
  const live = fetchJson<LiveData>("/live.json");
  await Promise.all([refreshStars(live), refreshVersion(live)]);
}

/** Defer live refresh until after paint — live data is non-critical. */
export function scheduleLiveDataRefresh(): void {
  if (typeof window === "undefined") return;

  const run = () => {
    void refreshLiveData();
  };

  if ("requestIdleCallback" in window) {
    window.requestIdleCallback(run, { timeout: 2_000 });
    return;
  }
  // @ts-expect-error: window.setTimeout is not typed
  window.setTimeout(run, 0);
}
