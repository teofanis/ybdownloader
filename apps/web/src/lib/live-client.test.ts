import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { REPO_API_URL } from "./github";
import { refreshLiveData } from "./live-client";

const MINUTE = 60_000;
const NOW = new Date("2026-01-10T12:00:00Z").getTime();

let githubStars: number | null;
let deployed: { stars: number; version: string } | null;
const fetchMock = vi.fn(async (url: string) => {
  const isGitHub = url === REPO_API_URL;
  const body = isGitHub
    ? githubStars !== null && { stargazers_count: githubStars }
    : deployed;
  return new Response(JSON.stringify(body || {}), { status: body ? 200 : 403 });
});

const badge = () => document.querySelector("[data-live-stars]")?.textContent;
const githubCalls = () =>
  fetchMock.mock.calls.filter(([url]) => url === REPO_API_URL).length;

function cacheStars(stars: number, ageMs: number) {
  localStorage.setItem(
    "ybdownload:stars",
    JSON.stringify({ stars, fetchedAt: NOW - ageMs })
  );
}

beforeEach(() => {
  vi.useFakeTimers({ now: NOW, toFake: ["Date"] });
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockClear();
  localStorage.clear();
  document.body.innerHTML = `
    <span data-live-stars>29</span>
    <a data-live-cta="download">Download v1.0.6</a>`;
  githubStars = 35;
  deployed = { stars: 30, version: "1.0.7" };
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("refreshLiveData", () => {
  it("shows GitHub's current count and the deployed version", async () => {
    await refreshLiveData();

    expect(badge()).toBe("35");
    expect(document.querySelector("a")?.textContent).toBe("Download v1.0.7");
  });

  it("does not ask GitHub again within 10 minutes", async () => {
    await refreshLiveData();
    githubStars = 40;
    await refreshLiveData();

    expect(githubCalls()).toBe(1);
    expect(badge()).toBe("35");
  });

  it("shows a stale count immediately, then the new one", async () => {
    cacheStars(33, 11 * MINUTE);
    const refresh = refreshLiveData();

    expect(badge()).toBe("33");
    await refresh;
    expect(badge()).toBe("35");
  });

  it("keeps the cached count when GitHub is rate limited", async () => {
    cacheStars(33, 11 * MINUTE);
    githubStars = null;
    await refreshLiveData();

    expect(badge()).toBe("33");
  });

  it("uses the deployed count without a cache or GitHub", async () => {
    githubStars = null;
    await refreshLiveData();

    expect(badge()).toBe("30");
  });

  it("ignores a cached count older than a day", async () => {
    cacheStars(12, 25 * 60 * MINUTE);
    githubStars = null;
    deployed = null;
    await refreshLiveData();

    expect(badge()).toBe("29");
  });

  it("ignores a corrupt cache", async () => {
    localStorage.setItem("ybdownload:stars", "{nope");
    await refreshLiveData();

    expect(badge()).toBe("35");
  });
});
