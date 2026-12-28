import type { ReactNode } from 'react';
import type { Locale, PluginAccessDTO, PluginAccessMode } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { Badge } from '@/shared/ui/badge';

export interface PluginAccessSummaryProps {
  access: PluginAccessDTO;
  locale: Locale;
}

/** Everything a plugin wants. Nothing is cut short: the user decides from this list. */
export function PluginAccessSummary({ access, locale }: PluginAccessSummaryProps) {
  const text = (key: string, values?: Record<string, string>) => t(locale, `plugins.${key}`, values);
  const accessBadge = (mode: PluginAccessMode) => (
    <Badge variant={mode === 'write' ? 'warning' : 'secondary'}>{text(`access.${mode}`)}</Badge>
  );

  return (
    <div className="space-y-3 text-[11px]">
      <Section title={text('level')}>
        <li>{text(`level.${access.level}`)}</li>
      </Section>
      <Section title={text('section.processes')}>
        {access.processes?.map((process) => (
          <li key={`${process.source} ${process.language_id ?? ''} ${process.command_line}`}>
            <code className="block whitespace-pre-wrap break-all rounded bg-black/40 px-2 py-1 font-mono text-foreground">
              {process.command_line}
            </code>
            <span className="text-muted-foreground">
              {text(`process.${process.source}`, { language: process.language_id ?? '' })}
            </span>
          </li>
        ))}
      </Section>
      <Section title={text('section.permissions')}>
        {access.permissions?.map((permission) => <li key={permission}>{text(`permission.${permission}`)}</li>)}
      </Section>
      <Section title={text('section.credentials')}>
        {access.credentials?.map(({ provider, env_var }) => (
          <li key={provider}>{text('credential.as', { provider, variable: env_var })}</li>
        ))}
      </Section>
      <Section title={text('section.environment')}>
        {access.environment?.map((name) => (
          <li key={name} className="font-mono">
            {name}
          </li>
        ))}
      </Section>
      <Section title={text('section.tools')}>
        {access.tools?.map((tool) => (
          <li key={tool.name} className="break-words">
            <span className="font-mono">{tool.name}</span> {accessBadge(tool.access)}
            {tool.description && <span className="text-muted-foreground"> {tool.description}</span>}
          </li>
        ))}
      </Section>
      <Section title={text('section.methods')}>
        {access.methods?.map((method) => (
          <li key={method.name}>
            <span className="font-mono">{method.name}</span> {accessBadge(method.access)}
          </li>
        ))}
      </Section>
      <Section title={text('section.panels')}>
        {access.panels?.map((panel) => (
          <li key={panel.id}>
            {panel.title} <span className="text-muted-foreground">({text(`location.${panel.location}`)})</span>
          </li>
        ))}
      </Section>
      <Section title={text('section.renderers')}>
        {access.renderers?.map((renderer) => (
          <li key={renderer.id}>
            {renderer.title}{' '}
            <span className="text-muted-foreground">({[renderer.kind, ...(renderer.extensions ?? [])].join(', ')})</span>
          </li>
        ))}
      </Section>
      <Section title={text('section.languages')}>
        {access.languages?.map((language) => <li key={language.id}>{language.name}</li>)}
      </Section>
    </div>
  );
}

function Section({ title, children }: { title: string; children: ReactNode[] | ReactNode | undefined }) {
  if (!children || (Array.isArray(children) && children.length === 0)) return null;
  return (
    <section>
      <h4 className="mb-1 font-medium text-muted-foreground">{title}</h4>
      <ul className="space-y-1 text-foreground/90">{children}</ul>
    </section>
  );
}
