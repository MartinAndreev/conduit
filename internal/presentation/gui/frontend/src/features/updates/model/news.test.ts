import { existsSync, readdirSync, statSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { earlierNews, news } from '../news';
import { isNewsDue, releasePostURL, skippedNews, type News } from './news';
import { updateSamples } from './samples';

const MAX_BYTES = 3_000_000;
const website = path.resolve(__dirname, '../../../../../../../../website');
const some: News = { version: '0.12.0', items: news.items };
const after = (current_version: string, seen_news: string, development = false) =>
  isNewsDue({ ...updateSamples.upToDate, current_version, seen_news, development }, some);

describe('news of a version', () => {
  it('are due once after an update', () => {
    expect(after('0.12.0', '')).toBe(true);
    expect(after('0.12.0', '0.11.0')).toBe(true);
    expect(after('0.12.1', '0.9.10')).toBe(true);
    expect(after('0.12.0', '0.12.0')).toBe(false);
    expect(after('0.12.1', '0.12.0')).toBe(false);
  });

  it('stay quiet when they are not for this copy', () => {
    expect(isNewsDue(undefined, some)).toBe(false);
    expect(after('0.11.0', '0.10.0')).toBe(false);
    expect(after('0.0.0-dev+1a2b3c4', '', true)).toBe(false);
    expect(isNewsDue({ ...updateSamples.upToDate, current_version: '0.12.0' }, { ...some, items: [] })).toBe(false);
  });

  it('names the versions that were skipped', () => {
    expect(skippedNews('0.12.0', ['0.14.0', '0.13.0', '0.12.0'])).toEqual(['0.14.0', '0.13.0']);
    expect(skippedNews('', ['0.13.0'])).toEqual([]);
  });
});

describe('the news in this build', () => {
  it('has two to five items with a text in both languages', () => {
    expect(news.items.length).toBeGreaterThanOrEqual(2);
    expect(news.items.length).toBeLessThanOrEqual(5);
    for (const item of news.items) {
      for (const text of [item.en, item.bg]) expect(Object.values(text).every((value) => value.trim())).toBe(true);
      expect(item.bg.title).not.toBe(item.en.title);
    }
  });

  it('is small enough to be a part of the app', () => {
    const folder = path.join(website, 'public/media', `v${news.version.replaceAll('.', '-')}`);
    const used = [...news.items.flatMap((item) => [item.gif, item.still])].map((url) => path.basename(url));
    const files = readdirSync(folder).filter((name) => used.includes(name));
    expect(files).toHaveLength(used.length);
    expect(files.reduce((sum, name) => sum + statSync(path.join(folder, name)).size, 0)).toBeLessThan(MAX_BYTES);
  });

  it('has a post for every link', () => {
    for (const version of [news.version, ...earlierNews]) {
      const slug = releasePostURL(version).split('/').at(-2);
      expect(existsSync(path.join(website, 'src/content/releases', `${slug}.md`)), slug).toBe(true);
    }
  });
});
