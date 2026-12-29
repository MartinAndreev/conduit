import type { Locale, PluginBuildProblemDTO, PluginDevelopmentDTO } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { Callout } from '@/shared/ui/callout';

/** The place of a mistake the way editors and terminals write it: panel.tsx:3:7. */
function placeOf({ file, line, column }: PluginBuildProblemDTO): string {
  return [file, line, line && column].filter(Boolean).join(':');
}

export function PluginBuildProblems({ problems, locale }: { problems?: PluginBuildProblemDTO[]; locale: Locale }) {
  if (!problems?.length) return null;
  return (
    <Callout tone="danger" title={t(locale, 'plugins.dev.problems')}>
      <ul className="space-y-0.5 font-mono text-[10.5px]">
        {problems.map((problem, index) => (
          <li key={index} className="whitespace-pre-wrap [overflow-wrap:anywhere]">
            {placeOf(problem)}: {problem.message}
          </li>
        ))}
      </ul>
    </Callout>
  );
}

export interface PluginDevelopmentLogsProps {
  development: PluginDevelopmentDTO;
  output?: string[];
  locale: Locale;
}

/** What an author looks at while the plugin reloads. */
export function PluginDevelopmentLogs({ development, output = [], locale }: PluginDevelopmentLogsProps) {
  const text = (key: string, values?: Record<string, string>) => t(locale, `plugins.${key}`, values);
  return (
    <div className="space-y-2">
      {development.reloaded_at && (
        <div className="text-muted-foreground">
          {text('dev.reloaded', { time: new Date(development.reloaded_at).toLocaleTimeString(locale) })}
        </div>
      )}
      <section aria-label={text('dev.output')}>
        <h4 className="text-muted-foreground">{text('dev.output')}</h4>
        <pre className="mt-1 max-h-48 overflow-auto rounded bg-black/40 p-2 font-mono text-[10px] text-muted-foreground">
          {output.join('\n') || text('dev.noOutput')}
        </pre>
      </section>
    </div>
  );
}
