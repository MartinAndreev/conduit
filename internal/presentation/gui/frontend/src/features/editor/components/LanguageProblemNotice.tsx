import type { Locale } from '@/shared/api/types';
import type { LanguageProblem } from '@/shared/lib/code-languages';
import { t } from '@/shared/lib/i18n';
import { Callout } from '@/shared/ui/callout';

export interface LanguageProblemNoticeProps {
  locale: Locale;
  languageName: string;
  problem: LanguageProblem;
  onDismiss: () => void;
}

/** Says why a file is shown without colors. */
export function LanguageProblemNotice({ locale, languageName, problem, onDismiss }: LanguageProblemNoticeProps) {
  return (
    <Callout tone="warning" variant="banner" className="shrink-0 border-t border-b-0 font-sans" onDismiss={onDismiss}>
      <span className="font-medium">{languageName}</span> · {t(locale, `editor.language.${problem}`)}
    </Callout>
  );
}
