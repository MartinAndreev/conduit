import { Callout } from '@/shared/ui/callout';
import type { PluginProblem } from '../model/installer';

/** Why something did not work, with the words of git or of the check below it. */
export function PluginProblemNote({ problem, onDismiss }: { problem: PluginProblem; onDismiss?: () => void }) {
  return (
    <Callout tone="danger" onDismiss={onDismiss}>
      {problem.text}
      {problem.detail && <div className="mt-1 whitespace-pre-wrap font-mono text-[10.5px] opacity-85">{problem.detail}</div>}
    </Callout>
  );
}
