import {
  isDesktopReleaseTag,
  isExtensionReleaseTag,
  partitionDesktopReleases,
  selectLatestDesktopRelease,
  type UpdateChannel,
} from "@ybdownload/shared/releases";
import { GITHUB_REPO_URL } from "@ybdownload/shared/urls";

const REPO = GITHUB_REPO_URL.replace("https://github.com/", "");

export const REPO_API_URL = `https://api.github.com/repos/${REPO}`;

export interface ReleaseAsset {
  name: string;
  browser_download_url: string;
  size: number;
}

export interface GitHubRelease {
  tag_name: string;
  name: string;
  published_at: string;
  html_url: string;
  body: string;
  assets: ReleaseAsset[];
  prerelease: boolean;
}

/** Build-time only. The token is optional and avoids rate limits on shared CI runners. */
function buildHeaders(): Record<string, string> {
  const token = process.env.GITHUB_TOKEN;
  return {
    Accept: "application/vnd.github+json",
    "User-Agent": "ybdownload-web",
    ...(token ? { Authorization: `Bearer ${token}` } : {}),
  };
}

async function fetchReleases(perPage = 20): Promise<GitHubRelease[]> {
  try {
    const response = await fetch(
      `${REPO_API_URL}/releases?per_page=${perPage}`,
      { headers: buildHeaders() }
    );
    if (!response.ok) return [];
    return (await response.json()) as GitHubRelease[];
  } catch {
    return [];
  }
}

export function isDesktopRelease(release: GitHubRelease): boolean {
  return isDesktopReleaseTag(release.tag_name);
}

export function isExtensionRelease(release: GitHubRelease): boolean {
  return isExtensionReleaseTag(release.tag_name);
}

export async function getDesktopReleases(): Promise<GitHubRelease[]> {
  const releases = await fetchReleases();
  return releases.filter(isDesktopRelease);
}

export async function getExtensionReleases(): Promise<GitHubRelease[]> {
  const releases = await fetchReleases();
  return releases.filter(isExtensionRelease);
}

export async function getLatestDesktopRelease(
  channel: UpdateChannel = "stable"
): Promise<GitHubRelease | null> {
  const releases = await getDesktopReleases();
  return selectLatestDesktopRelease(releases, channel);
}

export async function getDesktopReleaseSections(): Promise<{
  stable: GitHubRelease[];
  prerelease: GitHubRelease[];
}> {
  const releases = await getDesktopReleases();
  return partitionDesktopReleases(releases);
}

export async function getLatestExtensionRelease(): Promise<GitHubRelease | null> {
  const releases = await getExtensionReleases();
  return releases.find((release) => !release.prerelease) ?? null;
}

export function findAsset(
  release: GitHubRelease | null,
  pattern: RegExp
): ReleaseAsset | undefined {
  return release?.assets.find((asset) => pattern.test(asset.name));
}

export function formatBytes(bytes: number): string {
  if (bytes === 0) return "0 B";
  const units = ["B", "KB", "MB", "GB"];
  const index = Math.floor(Math.log(bytes) / Math.log(1024));
  const value = bytes / 1024 ** index;
  return `${value.toFixed(value >= 10 || index === 0 ? 0 : 1)} ${units[index]}`;
}

export function formatStarCount(count: number): string {
  if (count < 1000) return count.toLocaleString("en-US");
  const value = count / 1000;
  const digits = count >= 10000 ? 0 : 1;
  return `${value.toFixed(digits).replace(/\.0$/, "")}k`;
}

let starCountPromise: Promise<number> | undefined;

async function fetchRepoStarCount(): Promise<number> {
  try {
    const response = await fetch(REPO_API_URL, {
      headers: buildHeaders(),
    });
    if (!response.ok) return 0;
    const data = (await response.json()) as { stargazers_count: number };
    return data.stargazers_count ?? 0;
  } catch {
    return 0;
  }
}

export function getRepoStarCount(): Promise<number> {
  starCountPromise ??= fetchRepoStarCount();
  return starCountPromise;
}
