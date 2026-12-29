import { Callout } from '@/shared/ui/callout';
import { Field } from '@/shared/ui/field';
import { RadioGroup, RadioGroupItem } from '@/shared/ui/radio-group';
import { SearchableSelect } from '@/shared/ui/searchable-select';
import { t } from '@/shared/lib/i18n';
import type { AddressingMode, EffectiveBotProfile, Locale } from '@/shared/api/types';
import { decideAddressing, type AddressingChoice } from '../model/addressing';

export interface AddressingFieldsProps {
  value: AddressingChoice;
  onChange: (next: AddressingChoice) => void;
  /** Bots that can answer here at all: enabled, and part of the project if there is one. */
  bots: EffectiveBotProfile[];
  /** Bots in this chat; empty means every bot in `bots`. */
  memberIds?: string[];
  label?: string;
  locale?: Locale;
  disabled?: boolean;
  className?: string;
}

export function AddressingFields({
  value,
  onChange,
  bots,
  memberIds = [],
  label,
  locale = 'en',
  disabled,
  className,
}: AddressingFieldsProps) {
  const members = memberIds.length > 0 ? bots.filter((b) => memberIds.includes(b.id)) : bots;
  const decision = decideAddressing(value, bots.map((b) => b.id), memberIds);
  const chosen = bots.find((b) => b.id === value.botId);

  return (
    <div className={className}>
      <Field label={label ?? t(locale, 'addressing.label')}>
        <RadioGroup
          value={value.mode}
          disabled={disabled}
          onValueChange={(next) => {
            const mode = next as AddressingMode;
            onChange({ mode, botId: mode === 'default_bot' ? value.botId || members[0]?.id || '' : '' });
          }}
          className="text-[11px]"
        >
          <RadioGroupItem value="all">{t(locale, 'addressing.all')}</RadioGroupItem>
          <RadioGroupItem value="default_bot" disabled={members.length === 0}>
            {t(locale, 'addressing.defaultBot')}
          </RadioGroupItem>
          <RadioGroupItem value="explicit_only">{t(locale, 'addressing.explicit')}</RadioGroupItem>
        </RadioGroup>
      </Field>
      {value.mode === 'default_bot' && (
        <div className="mt-1.5 space-y-1.5">
          <SearchableSelect
            ariaLabel={t(locale, 'addressing.bot')}
            value={decision === 'as_configured' ? value.botId : ''}
            onValueChange={(botId) => onChange({ mode: 'default_bot', botId })}
            options={members.map((b) => ({ value: b.id, label: b.name, sublabel: b.handle }))}
            placeholder={t(locale, 'addressing.bot')}
            searchPlaceholder={t(locale, 'addressing.searchBots')}
            emptyLabel={t(locale, 'addressing.noBots')}
            countNoun={t(locale, 'addressing.botsNoun')}
            disabled={disabled}
          />
          {decision !== 'as_configured' && (
            <Callout tone="warning">
              {chosen?.handle ?? (value.botId ? `@${value.botId}` : '')}{' '}
              {t(locale, decision === 'bot_missing' ? 'addressing.botMissing' : 'addressing.botNotMember')}
            </Callout>
          )}
        </div>
      )}
    </div>
  );
}
