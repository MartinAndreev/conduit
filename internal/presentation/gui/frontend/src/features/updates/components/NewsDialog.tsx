import { useRef, useState, type RefObject } from 'react';
import { ChevronLeft, ChevronRight } from 'lucide-react';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogCloseButton,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Link } from '@/shared/ui/link';
import { t } from '@/shared/lib/i18n';
import { openExternalURL } from '@/shared/lib/openExternal';
import type { Locale } from '@/shared/api/types';
import { releasePostURL, type News } from '../model/news';

export interface NewsDialogProps {
  open: boolean;
  onClose: () => void;
  news: News;
  /** Older versions that the user has not seen either. */
  skipped?: string[];
  locale: Locale;
}

/** The most important changes of a version, one at a time with a short clip. */
export function NewsDialog({ open, onClose, ...body }: NewsDialogProps) {
  const next = useRef<HTMLButtonElement>(null);
  return (
    <Dialog open={open} onOpenChange={(stays) => !stays && onClose()}>
      <DialogContent
        size="xl"
        className="overflow-hidden"
        onOpenAutoFocus={(event) => {
          event.preventDefault();
          next.current?.focus();
        }}
      >
        <NewsBody {...body} onClose={onClose} nextRef={next} />
      </DialogContent>
    </Dialog>
  );
}

function NewsBody({
  news,
  skipped = [],
  locale,
  onClose,
  nextRef,
}: Omit<NewsDialogProps, 'open'> & { nextRef: RefObject<HTMLButtonElement | null> }) {
  const [at, setAt] = useState(0);
  const last = news.items.length - 1;
  const item = news.items[at];
  const { title, text, alt } = item[locale];
  const go = (to: number) => setAt(Math.min(last, Math.max(0, to)));

  return (
    <div
      className="flex min-h-0 flex-col"
      onKeyDown={(event) => {
        if (event.key === 'ArrowRight') go(at + 1);
        if (event.key === 'ArrowLeft') go(at - 1);
      }}
    >
      <DialogHeader>
        <DialogTitle>{t(locale, 'updates.news.title', { version: news.version })}</DialogTitle>
        <DialogCloseButton label={t(locale, 'updates.close')} />
      </DialogHeader>
      <div className="min-h-0 flex-1 overflow-y-auto">
        <picture key={item.gif}>
          <source media="(prefers-reduced-motion: reduce)" srcSet={item.still} />
          <img
            src={item.gif}
            alt={alt}
            width={1200}
            height={698}
            className="aspect-[1200/698] h-auto w-full border-b border-border bg-background"
          />
        </picture>
        <div aria-live="polite" className="min-h-24 space-y-1.5 px-5 py-4">
          <h3 className="flex items-center gap-2 text-sm font-semibold text-foreground">
            {title}
            {item.keys && (
              <kbd className="rounded border border-border bg-background px-1.5 py-0.5 font-mono text-[10px] font-normal text-muted-foreground">
                {item.keys}
              </kbd>
            )}
          </h3>
          <DialogDescription>{text}</DialogDescription>
        </div>
        {skipped.length > 0 && (
          <p className="flex flex-wrap items-center gap-x-2 px-5 pb-3 text-[11px] text-muted-foreground">
            {t(locale, 'updates.news.skipped')}
            {skipped.map((version) => (
              <Link key={version} href={releasePostURL(version)} onOpen={openExternalURL}>
                v{version}
              </Link>
            ))}
          </p>
        )}
      </div>
      <DialogFooter className="border-t border-border px-5 py-3">
        <Button variant="ghost" className="mr-auto" onClick={() => openExternalURL(releasePostURL(news.version))}>
          {t(locale, 'updates.news.all')}
        </Button>
        {last > 0 && (
          <span className="px-1 text-[11px] tabular-nums text-muted-foreground">
            {t(locale, 'updates.news.position', { at: at + 1, count: last + 1 })}
          </span>
        )}
        {last > 0 && (
          <Button variant="outline" disabled={at === 0} onClick={() => go(at - 1)}>
            <ChevronLeft className="h-3.5 w-3.5" />
            {t(locale, 'updates.news.back')}
          </Button>
        )}
        <Button ref={nextRef} onClick={() => (at === last ? onClose() : go(at + 1))}>
          {t(locale, at === last ? 'updates.news.done' : 'updates.news.next')}
          {at < last && <ChevronRight className="h-3.5 w-3.5" />}
        </Button>
      </DialogFooter>
    </div>
  );
}
