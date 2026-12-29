export const FILE_HREF = '#conduit-file=';

// Constructs the notes preview has always shown as ordinary text.
const PLAIN_TEXT = ['codeIndented', 'setextUnderline', 'htmlFlow', 'htmlText'];

export function remarkNotesSyntax(this: { data: () => object }) {
  const data = this.data() as { micromarkExtensions?: object[] };
  (data.micromarkExtensions ??= []).push({ disable: { null: PLAIN_TEXT } });
}

function fileLink(path: string): string {
  const label = path.replace(/[!-/:-@[-`{-~]/g, '\\$&');
  const target = encodeURIComponent(path).replace(/[()]/g, (c) => (c === '(' ? '%28' : '%29'));
  return `[${label}](${FILE_HREF}${target})`;
}

const CODE_SPAN = /(`+[^`]*`+)/;
const PLAIN_QUOTE = /^\s*>\s?(?![-*+]\s|\d+\.\s|```|~~~|#|\||>)\S/;

/** Turns `[[file:path]]` into links and keeps every line of a quote on its own line. */
export function prepareNoteMarkdown(raw: string): string {
  const out: string[] = [];
  let inFence = false;
  let afterQuote = false;
  for (const line of raw.replace(/\r\n/g, '\n').split('\n')) {
    const fence = line.trim().startsWith('```');
    if (inFence || fence) {
      if (fence) inFence = !inFence;
      afterQuote = false;
      out.push(line);
      continue;
    }
    const quote = PLAIN_QUOTE.test(line);
    if (quote && afterQuote) out.push('>');
    afterQuote = quote;
    out.push(
      line
        .split(CODE_SPAN)
        .map((part, i) =>
          i % 2 ? part : part.replace(/\[\[file:([^\]]+)\]\]/g, (_, path: string) => fileLink(path.trim())),
        )
        .join(''),
    );
  }
  return out.join('\n');
}
