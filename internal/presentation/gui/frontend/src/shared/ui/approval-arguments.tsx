import type { ApprovalCardDTO, Locale } from '@/shared/api/types';
import { isPluginTool } from '@/shared/lib/approvals';
import { formatApprovalArgsForDisplay, listApprovalArgs } from '@/shared/lib/format-approval-args';
import { t } from '@/shared/lib/i18n';
import { cn } from '@/shared/lib/utils';

export interface ApprovalArgumentsProps {
  card: Pick<ApprovalCardDTO, 'tool_name' | 'canonical_args_json'>;
  locale: Locale;
}

const box =
  'overflow-auto rounded border border-border/60 bg-background/70 px-2.5 py-1.5 font-mono text-[10.5px] text-foreground/85 whitespace-pre-wrap [overflow-wrap:anywhere]';

/** Exactly what the tool will get when the card is approved. */
export function ApprovalArguments({ card, locale }: ApprovalArgumentsProps) {
  const json = card.canonical_args_json;
  if (!isPluginTool(card)) {
    return <pre className={cn(box, 'max-h-48')}>{formatApprovalArgsForDisplay(json)}</pre>;
  }
  const listed = listApprovalArgs(json);
  const args = listed?.length ? listed : [{ name: 'JSON', value: json }];
  return (
    <dl className="space-y-1.5">
      {args.map(({ name, value }) => (
        <div key={name}>
          <dt className="font-mono text-[10px] text-muted-foreground">{name}</dt>
          <dd>
            <pre className={cn(box, 'max-h-80')} tabIndex={0}>
              {value}
            </pre>
            {isTall(value) && <p className="text-[10.5px] text-warning">{t(locale, 'approval.scroll')}</p>}
          </dd>
        </div>
      ))}
    </dl>
  );
}

/** macOS hides scroll bars, so the end of a long query could be missed. Counts the lines of a narrow box. */
function isTall(value: string): boolean {
  const lines = value.split('\n').reduce((sum, line) => sum + Math.max(1, Math.ceil(line.length / 50)), 0);
  return lines > 17;
}
