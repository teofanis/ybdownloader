import { formatVersion } from "@ybdownload/shared/urls";
import { formatStarCount } from "./github";

/** Used when the latest release couldn't be fetched. */
export const UNKNOWN_VERSION = "latest";

export interface LiveData {
  stars: number;
  version: string;
  builtAt: string;
}

export function desktopVersion(tagName: string | null | undefined): string {
  return tagName ? formatVersion(tagName) : UNKNOWN_VERSION;
}

export function buildLiveData(stars: number, tagName: string | null): LiveData {
  return {
    stars,
    version: desktopVersion(tagName),
    builtAt: new Date().toISOString(),
  };
}

export function downloadCtaLabel(version: string): string {
  return version === UNKNOWN_VERSION
    ? "Download latest version"
    : `Download v${version}`;
}

export function desktopTitleLabel(version: string): string {
  return version === UNKNOWN_VERSION
    ? "Desktop app"
    : `Desktop app v${version}`;
}

export function starBadgeLabel(stars: number): string {
  return formatStarCount(stars);
}

export function starLinkAriaLabel(appName: string, stars: number): string {
  if (stars > 0) {
    return `Star ${appName} on GitHub (${stars.toLocaleString("en-US")} stars)`;
  }
  return `Star ${appName} on GitHub`;
}

export interface LiveDom {
  querySelectorAll(selector: string): Iterable<Element>;
}

function setTextIfChanged(element: Element, value: string): void {
  if (element.textContent !== value) {
    element.textContent = value;
  }
}

function setAriaLabelIfChanged(element: Element, value: string): void {
  if (element.getAttribute("aria-label") !== value) {
    element.setAttribute("aria-label", value);
  }
}

/** 0 means the count couldn't be fetched, so it is never shown. */
export function isStarCount(value: unknown): value is number {
  return Number.isInteger(value) && (value as number) > 0;
}

export function patchStars(
  root: LiveDom,
  stars: number,
  appName: string
): void {
  const starsLabel = starBadgeLabel(stars);
  const linkLabel = starLinkAriaLabel(appName, stars);

  for (const element of root.querySelectorAll("[data-live-stars]")) {
    setTextIfChanged(element, starsLabel);
    element.removeAttribute("hidden");
  }

  for (const link of root.querySelectorAll("[data-live-stars-link]")) {
    setAriaLabelIfChanged(link, linkLabel);
  }
}

export function patchVersion(root: LiveDom, version: string): void {
  if (version === UNKNOWN_VERSION) return;

  for (const element of root.querySelectorAll("[data-live-version]")) {
    setTextIfChanged(element, version);
  }

  for (const element of root.querySelectorAll('[data-live-cta="download"]')) {
    setTextIfChanged(element, downloadCtaLabel(version));
  }

  for (const element of root.querySelectorAll('[data-live-title="desktop"]')) {
    setTextIfChanged(element, desktopTitleLabel(version));
  }
}
