import { Component, type ErrorInfo, type ReactNode } from 'react';
import { Button } from './button';
import { Callout } from './callout';
import { t } from '@/shared/lib/i18n';
import type { Locale } from '@/shared/api/types';

export interface CrashScreenProps {
  error: Error;
  locale: Locale;
  onReload?: () => void;
}

/** Shown in place of a page that could not be drawn. */
export function CrashScreen({ error, locale, onReload = () => window.location.reload() }: CrashScreenProps) {
  return (
    <main className="flex h-screen w-full items-center justify-center bg-background p-6 text-foreground">
      <div className="w-full max-w-md space-y-4 text-xs leading-relaxed">
        <h1 className="text-balance text-base font-semibold">{t(locale, 'crash.title')}</h1>
        <p>{t(locale, 'crash.text')}</p>
        <Callout tone="danger">
          <span className="break-words font-mono">{error.message || error.name}</span>
        </Callout>
        <div className="flex justify-end">
          <Button onClick={onReload}>{t(locale, 'crash.reload')}</Button>
        </div>
      </div>
    </main>
  );
}

/** Without it an error while drawing leaves the window empty. */
export class CrashBoundary extends Component<{ locale: Locale; children: ReactNode }, { error: Error | null }> {
  state: { error: Error | null } = { error: null };

  static getDerivedStateFromError(error: unknown) {
    return { error: error instanceof Error ? error : new Error(String(error)) };
  }

  componentDidCatch(error: unknown, info: ErrorInfo) {
    console.error('Conduit could not draw its window:', error, info.componentStack);
  }

  render() {
    const { error } = this.state;
    return error ? <CrashScreen error={error} locale={this.props.locale} /> : this.props.children;
  }
}
