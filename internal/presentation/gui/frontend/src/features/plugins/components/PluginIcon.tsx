import { findPluginIcon } from '../model/icons';

/** An icon by its name in a manifest or a panel. An unknown name gives the general plugin icon. */
export function PluginIcon({ name, className = 'h-3.5 w-3.5 shrink-0' }: { name?: string; className?: string }) {
  const Icon = findPluginIcon(name);
  return <Icon aria-hidden className={className} />;
}
