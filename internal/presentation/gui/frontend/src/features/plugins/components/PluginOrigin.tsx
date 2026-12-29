import { Plug } from 'lucide-react';
import type { Locale } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';

/** Says which plugin asks, in everything that is drawn outside of its panel. */
export function PluginOrigin({ name, locale }: { name: string; locale: Locale }) {
  return (
    <span className="flex min-w-0 items-center gap-1 text-[10.5px] font-medium normal-case tracking-normal text-muted-foreground">
      <Plug aria-hidden className="h-3 w-3 shrink-0" />
      <span className="truncate">{t(locale, 'plugins.panel.from', { name })}</span>
    </span>
  );
}
