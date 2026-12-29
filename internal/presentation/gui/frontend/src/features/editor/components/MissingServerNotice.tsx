import type { Locale } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { Callout } from '@/shared/ui/callout';
import type { MissingServer } from '../hooks/useCodeEditor';
import { useDismissedServers } from '../hooks/useDismissedServers';

/** Says that a file has a language server, but it is not installed. Once closed, it stays closed for that server. */
export function MissingServerNotice({ locale, server }: { locale: Locale; server: MissingServer }) {
  const { isDismissed, dismiss } = useDismissedServers();
  if (isDismissed(server.id)) return null;
  return (
    <Callout variant="banner" className="shrink-0 border-t border-b-0" onDismiss={() => dismiss(server.id)}>
      <span className="font-medium">{server.name}</span> · {t(locale, 'editor.lsp.missing')}
      {server.installHint && (
        <>
          {' '}
          {t(locale, 'editor.lsp.install')} <code className="font-mono select-all">{server.installHint}</code>
        </>
      )}
    </Callout>
  );
}
