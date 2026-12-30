import { Children, type ReactNode } from 'react';
import type { Locale, PluginAccessDTO, PluginAccessMode, PluginAgentToolDTO } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { Badge } from '@/shared/ui/badge';

export interface PluginAccessSummaryProps {
  access: PluginAccessDTO;
  /** The tools that agents have right now, for a plugin that names them only while it runs. */
  agentTools?: PluginAgentToolDTO[];
  locale: Locale;
}

/** Everything a plugin wants. Nothing is cut short: the user decides from this list. */
export function PluginAccessSummary({ access, agentTools, locale }: PluginAccessSummaryProps) {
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
            {process.downloads_code && <p className="text-warning">{text('process.downloads')}</p>}
          </li>
        ))}
      </Section>
      <Section title={text('section.permissions')}>
        {access.permissions?.map((permission) => <li key={permission}>{text(`permission.${permission}`)}</li>)}
      </Section>
      <Section title={text('section.events')}>
        {access.events?.map((event) => <li key={event}>{text(`event.${event}`)}</li>)}
        {(access.events?.length ?? 0) > 0 && !access.permissions?.includes('messages.read') && (
          <li key="note" className="text-muted-foreground">
            {text('eventsWithoutText')}
          </li>
        )}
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
        {access.tools_from_server && <li key="server">{text('toolsFromServer')}</li>}
        {access.tools?.map((tool) => (
          <li key={tool.name} className="break-words">
            <span className="font-mono">{tool.name}</span> {accessBadge(tool.access)}
            {tool.description && <span className="text-muted-foreground"> {tool.description}</span>}
          </li>
        ))}
        {access.tools_from_server &&
          agentTools?.map((tool) => (
            <li key={tool.name} className="break-words">
              <span className="font-mono">{tool.tool}</span> {accessBadge(tool.access)}
            </li>
          ))}
        {(access.tools_from_server || access.tools?.some((tool) => tool.access === 'write')) && (
          <li key="ask" className="text-muted-foreground">
            {text('toolsAsk')}
          </li>
        )}
      </Section>
      <Section title={text('section.connections')}>
        {access.connections && [
          ...access.connections.fields.map((field) => (
            <li key={field.id} className="break-words">
              {field.type === 'secret' ? text('connections.secret', { label: field.label }) : field.label}
            </li>
          )),
          <li key="access" className="text-muted-foreground">
            {text(access.connections.allow_write_toggle ? 'connections.writeOffered' : 'connections.readOnly')}
          </li>,
        ]}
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
            {panel.kind === 'html' && <OwnPageNote locale={locale} />}
          </li>
        ))}
      </Section>
      <Section title={text('section.renderers')}>
        {access.renderers?.map((renderer) => (
          <li key={renderer.id}>
            {renderer.title}{' '}
            <span className="text-muted-foreground">({[renderer.kind, ...(renderer.extensions ?? [])].join(', ')})</span>
            <OwnPageNote locale={locale} />
          </li>
        ))}
      </Section>
      <Section title={text('section.languages')}>
        {access.languages?.map((language) => <li key={language.id}>{language.name}</li>)}
      </Section>
    </div>
  );
}

function OwnPageNote({ locale }: { locale: Locale }) {
  return <p className="text-muted-foreground">{t(locale, 'plugins.ownPage')}</p>;
}

function Section({ title, children }: { title: string; children: ReactNode[] | ReactNode | undefined }) {
  if (Children.toArray(children).length === 0) return null;
  return (
    <section>
      <h4 className="mb-1 font-medium text-muted-foreground">{title}</h4>
      <ul className="space-y-1 text-foreground/90">{children}</ul>
    </section>
  );
}
