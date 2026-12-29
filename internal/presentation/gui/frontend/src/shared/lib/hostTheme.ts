const THEME_VARS = [
  '--background',
  '--foreground',
  '--card',
  '--card-foreground',
  '--panel',
  '--popover',
  '--popover-foreground',
  '--primary',
  '--primary-foreground',
  '--secondary',
  '--secondary-foreground',
  '--muted',
  '--muted-foreground',
  '--accent',
  '--accent-foreground',
  '--destructive',
  '--success',
  '--warning',
  '--border',
  '--input',
  '--ring',
  '--radius',
  '--font-sans',
  '--font-mono',
  '--conduit-chat-font-size',
  '--conduit-code-font-size',
] as const;

const CHART_VARS = {
  dark: {
    '--chart-1': '#8b5cf6',
    '--chart-2': '#38bdf8',
    '--chart-3': '#34d399',
    '--chart-4': '#fbbf24',
    '--chart-5': '#f472b6',
    '--diagram-line': 'rgba(148, 163, 184, 0.55)',
  },
  light: {
    '--chart-1': '#7c3aed',
    '--chart-2': '#0284c7',
    '--chart-3': '#059669',
    '--chart-4': '#d97706',
    '--chart-5': '#db2777',
    '--diagram-line': 'rgba(71, 85, 105, 0.5)',
  },
};

export interface HostTheme {
  colorScheme: 'dark' | 'light';
  vars: Record<string, string>;
}

/** The colors and fonts of the app, for pages that can't read its styles. */
export function readHostTheme(): HostTheme {
  const root = document.documentElement;
  const computed = window.getComputedStyle(root);
  const isLight = root.classList.contains('light') || root.dataset.theme === 'light';
  const colorScheme = isLight ? 'light' : 'dark';
  const vars: Record<string, string> = {};
  for (const name of THEME_VARS) {
    const value = computed.getPropertyValue(name).replace(/[;{}<>\\]/g, '').trim();
    if (value) vars[name] = value;
  }
  return { colorScheme, vars: { ...vars, ...CHART_VARS[colorScheme] } };
}

export function onHostThemeChange(listener: () => void): () => void {
  const observer = new MutationObserver(listener);
  observer.observe(document.documentElement, {
    attributes: true,
    attributeFilter: ['style', 'class', 'data-theme'],
  });
  return () => observer.disconnect();
}
