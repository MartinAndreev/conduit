import type { News } from '../model/news';
import { v0_12_0 } from './v0-12-0';

/** What the dialog shows. docs/RELEASE.md tells how to change it for a new version. */
export const news: News = v0_12_0;

/** Older versions that also had news, the newest first. Who skipped them gets links to their posts. */
export const earlierNews: string[] = [];
