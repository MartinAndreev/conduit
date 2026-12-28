export interface PRCommentDetailBlock {
  summary: string;
  markdown: string;
}

export interface NormalizedPRComment {
  badges: string[];
  markdown: string;
  details: PRCommentDetailBlock[];
}

const SEVERITY_BADGE_RE = /^(P[0-4]|critical|high|medium|low|bug|security|warning|info|nit|style|perf)$/i;

function decodeBasicEntities(text: string): string {
  return text
    .replace(/&nbsp;/gi, ' ')
    .replace(/&amp;/gi, '&')
    .replace(/&lt;/gi, '<')
    .replace(/&gt;/gi, '>')
    .replace(/&quot;/gi, '"')
    .replace(/&#39;/gi, "'");
}

function cleanInlineHtmlToMarkdown(input: string, badges: string[]): string {
  let text = input;

  // Strip HTML comments (Greptile/CodeRabbit/GitHub bots embed hidden metadata comments).
  text = text.replace(/<!--[\s\S]*?-->/g, '');

  // Extract linked badge images like <a href=""><img alt="P1" src="..." align="top"></a>.
  text = text.replace(
    /<a\b[^>]*>\s*<img\b([^>]*)>\s*<\/a>/gi,
    (_match, attrs: string) => {
      const altMatch = /\balt\s*=\s*(?:"([^"]*)"|'([^']*)')/i.exec(attrs);
      const alt = decodeBasicEntities((altMatch?.[1] ?? altMatch?.[2] ?? '').trim());
      if (alt && (SEVERITY_BADGE_RE.test(alt) || alt.length <= 16)) {
        if (!badges.includes(alt)) badges.push(alt);
        return '';
      }
      return alt;
    },
  );

  // Extract standalone <img> tags (e.g. badge SVGs).
  text = text.replace(/<img\b([^>]*)>/gi, (_match, attrs: string) => {
    const altMatch = /\balt\s*=\s*(?:"([^"]*)"|'([^']*)')/i.exec(attrs);
    const alt = decodeBasicEntities((altMatch?.[1] ?? altMatch?.[2] ?? '').trim());
    if (alt && (SEVERITY_BADGE_RE.test(alt) || alt.length <= 16)) {
      if (!badges.includes(alt)) badges.push(alt);
      return '';
    }
    return alt;
  });

  // Convert simple <a href="...">label</a> links into Markdown links (safe protocols only).
  text = text.replace(
    /<a\b[^>]*\bhref\s*=\s*(?:"([^"]*)"|'([^']*)')[^>]*>([\s\S]*?)<\/a>/gi,
    (_match, href1: string, href2: string, label: string) => {
      const href = (href1 ?? href2 ?? '').trim();
      const cleanLabel = label.replace(/<[^>]+>/g, '').trim();
      if (!cleanLabel) return '';
      if (/^https?:\/\//i.test(href)) {
        return `[${cleanLabel}](${href})`;
      }
      return cleanLabel;
    },
  );

  // Convert common inline HTML formatting tags to Markdown.
  text = text.replace(/<br\s*\/?>/gi, '\n');
  text = text.replace(/<(?:strong|b)\b[^>]*>([\s\S]*?)<\/(?:strong|b)>/gi, '**$1**');
  text = text.replace(/<(?:em|i)\b[^>]*>([\s\S]*?)<\/(?:em|i)>/gi, '*$1*');
  text = text.replace(/<code\b[^>]*>([\s\S]*?)<\/code>/gi, '`$1`');

  // Unwrap block/inline wrapper tags that markdown renderers otherwise print verbatim.
  text = text.replace(/<\/?(?:p|div|span|sub|sup|picture|source|font|center|table|thead|tbody|tr|td|th|a)\b[^>]*>/gi, '');

  // Collapse excess blank lines and tidy leading whitespace on the first line.
  text = text.replace(/\r\n/g, '\n').replace(/\n{3,}/g, '\n\n').trim();
  return text;
}

/**
 * Normalizes GitHub/GitLab PR review comments (including bot HTML badges and
 * `<details><summary>` blocks) into clean Markdown plus extracted badges and
 * collapsible detail sections.
 */
export function normalizePRCommentMarkdown(raw: string): NormalizedPRComment {
  const badges: string[] = [];
  const details: PRCommentDetailBlock[] = [];

  // Extract <details><summary>...</summary>...</details> blocks before inline cleanup.
  const withoutDetails = raw.replace(
    /<details\b[^>]*>[\s\S]*?<summary\b[^>]*>([\s\S]*?)<\/summary>([\s\S]*?)<\/details>/gi,
    (_match, rawSummary: string, rawBody: string) => {
      const summary = decodeBasicEntities(rawSummary.replace(/<[^>]+>/g, '').trim()) || 'Details';
      const detailBadges: string[] = [];
      const bodyMd = cleanInlineHtmlToMarkdown(rawBody, detailBadges);
      if (bodyMd) {
        details.push({ summary, markdown: bodyMd });
      }
      return '';
    },
  );

  const markdown = cleanInlineHtmlToMarkdown(withoutDetails, badges);
  return { badges, markdown, details };
}
