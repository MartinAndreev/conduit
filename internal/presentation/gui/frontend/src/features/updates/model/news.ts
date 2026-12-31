import type { Locale, UpdateStatusDTO } from '@/shared/api/types';

export interface NewsText {
  title: string;
  /** One or two sentences. */
  text: string;
  /** What the clip shows, for people who don't see it. */
  alt: string;
}

export interface NewsItem extends Record<Locale, NewsText> {
  gif: string;
  /** Shown in place of the clip to people who asked their system for less motion. */
  still: string;
  /** The shortcut, when there is one. */
  keys?: string;
}

/** The most important changes of one version. */
export interface News {
  version: string;
  items: NewsItem[];
}

function isNewer(version: string, than: string): boolean {
  const parts = (value: string) => value.split(/[-+]/)[0].split('.').map(Number);
  const [a, b] = [parts(version), parts(than)];
  for (let i = 0; i < 3; i++) {
    if ((a[i] || 0) !== (b[i] || 0)) return (a[i] || 0) > (b[i] || 0);
  }
  return false;
}

/** Whether to show the news without being asked: once after an update, and never in a build from source. */
export function isNewsDue(status: UpdateStatusDTO | undefined, news: News): boolean {
  if (!status || status.development || news.items.length === 0) return false;
  return !isNewer(news.version, status.current_version) && isNewer(news.version, status.seen_news);
}

/** The versions with news between the last one that the user saw and this one. */
export function skippedNews(seen: string, earlier: string[]): string[] {
  return seen ? earlier.filter((version) => isNewer(version, seen)) : [];
}

export function releasePostURL(version: string): string {
  return `https://martinandreev.github.io/conduit/releases/v${version.replaceAll('.', '-')}/`;
}
