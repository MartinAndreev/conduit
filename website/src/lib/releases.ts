import type { CollectionEntry } from "astro:content";

export type ReleaseEntry = CollectionEntry<"releases">;

export function getPublishedReleases(
  entries: readonly ReleaseEntry[],
): readonly ReleaseEntry[] {
  return entries
    .filter((entry) => !entry.data.draft)
    .toSorted((left, right) => {
      const dateDifference =
        right.data.publishedAt.getTime() - left.data.publishedAt.getTime();
      return dateDifference || right.id.localeCompare(left.id, "en", { numeric: true });
    });
}

/** The desktop app and the Go rewrite start with v0.8.0. */
export function isTerminalOnly(entry: ReleaseEntry): boolean {
  const minor = /^v?0\.(\d+)\./u.exec(entry.data.version ?? "")?.[1];
  return minor !== undefined && Number(minor) < 8;
}

export function formatReleaseDate(date: Date): string {
  return new Intl.DateTimeFormat("en", {
    day: "numeric",
    month: "long",
    timeZone: "UTC",
    year: "numeric",
  }).format(date);
}
