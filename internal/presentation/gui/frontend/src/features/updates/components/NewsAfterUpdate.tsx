import { useEffect, useState } from 'react';
import type { DaemonTransport } from '@/shared/api/http';
import type { Locale } from '@/shared/api/types';
import { useUpdates } from '../hooks/useUpdates';
import { isNewsDue, skippedNews } from '../model/news';
import { earlierNews, news } from '../news';
import { NewsDialog } from './NewsDialog';

const LOOK_AGAIN_MS = 1000;
const OTHER_DIALOG = '[role="dialog"], [role="alertdialog"]';

export interface NewsAfterUpdateProps {
  /** Without it, like on a phone, there are no news. */
  transport: DaemonTransport | null | undefined;
  /** True while something waits for an answer from the user. */
  busy: boolean;
  locale: Locale;
}

/** Shows the news once after an update, when nothing else is open. All windows share the one answer. */
export function NewsAfterUpdate({ transport, busy, locale }: NewsAfterUpdateProps) {
  const { status, seeNews } = useUpdates(transport);
  const [shown, setShown] = useState(false);
  const [closed, setClosed] = useState(false);
  const due = isNewsDue(status, news) && !closed;

  useEffect(() => {
    if (!due || shown || busy) return;
    const showWhenFree = () => {
      if (!document.querySelector(OTHER_DIALOG)) setShown(true);
    };
    showWhenFree();
    const timer = window.setInterval(showWhenFree, LOOK_AGAIN_MS);
    return () => window.clearInterval(timer);
  }, [due, shown, busy]);

  return (
    <NewsDialog
      open={due && shown}
      onClose={() => {
        setClosed(true);
        seeNews.mutate(news.version);
      }}
      news={news}
      skipped={skippedNews(status?.seen_news ?? '', earlierNews)}
      locale={locale}
    />
  );
}
