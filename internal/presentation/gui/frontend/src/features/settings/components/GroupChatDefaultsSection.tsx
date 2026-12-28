import { AddressingFields, addressingChoice, useChatDefaults, useUpdateChatDefaults } from '@/features/chat';
import { Callout } from '@/shared/ui/callout';
import { t } from '@/shared/lib/i18n';
import type { DaemonTransport } from '@/shared/api/http';
import type { EffectiveBotProfile, Locale } from '@/shared/api/types';

export function GroupChatDefaultsSection({
  transport,
  bots,
  locale,
}: {
  transport: DaemonTransport;
  bots: EffectiveBotProfile[];
  locale: Locale;
}) {
  const query = useChatDefaults(transport);
  const update = useUpdateChatDefaults(transport);
  const error = update.error ?? query.error;

  return (
    <section className="space-y-2">
      <h2 className="text-xs font-medium text-muted-foreground">{t(locale, 'addressing.globalTitle')}</h2>
      <div className="space-y-2 rounded-xl border border-border bg-card px-3.5 py-3 sm:px-4">
        <p className="text-[11px] text-muted-foreground">{t(locale, 'addressing.globalHint')}</p>
        {error && (
          <Callout tone="danger">
            {update.error ? error.message : t(locale, 'addressing.loadFailed')}
          </Callout>
        )}
        <AddressingFields
          value={addressingChoice(query.data)}
          onChange={(next) =>
            update.mutate({ default_addressing: next.mode, default_bot_id: next.botId || undefined })
          }
          bots={bots.filter((b) => b.enabled)}
          disabled={!query.data || update.isPending}
          locale={locale}
          className="max-w-sm"
        />
      </div>
    </section>
  );
}
