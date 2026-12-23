export type UIScalePreset = 'compact' | 'default' | 'comfortable' | 'large';
export type UIFontPreset = 'system' | 'inter' | 'humanist' | 'rounded';
export type CodeFontPreset = 'sf-mono' | 'jetbrains' | 'fira' | 'system-mono';

export interface AppearanceTypographyPrefs {
  uiScale: UIScalePreset;
  chatFontSize: number;
  codeFontSize: number;
  uiFontFamily: UIFontPreset;
  codeFontFamily: CodeFontPreset;
}

export const DEFAULT_APPEARANCE_PREFS: AppearanceTypographyPrefs = {
  uiScale: 'default',
  chatFontSize: 14,
  codeFontSize: 12.5,
  uiFontFamily: 'system',
  codeFontFamily: 'sf-mono',
};

const UI_SCALE_PX: Record<UIScalePreset, number> = {
  compact: 13,
  default: 14,
  comfortable: 15,
  large: 16,
};

const UI_FONT_STACKS: Record<UIFontPreset, string> = {
  system: '-apple-system, BlinkMacSystemFont, "SF Pro Text", "Inter", "Segoe UI", system-ui, sans-serif',
  inter: '"Inter", -apple-system, BlinkMacSystemFont, "Segoe UI", system-ui, sans-serif',
  humanist: '"Avenir Next", "Segoe UI", "Helvetica Neue", system-ui, sans-serif',
  rounded: 'ui-rounded, "SF Pro Rounded", -apple-system, BlinkMacSystemFont, system-ui, sans-serif',
};

const CODE_FONT_STACKS: Record<CodeFontPreset, string> = {
  'sf-mono': '"SF Mono", "JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
  jetbrains: '"JetBrains Mono", "SF Mono", ui-monospace, Menlo, Consolas, monospace',
  fira: '"Fira Code", "SF Mono", "JetBrains Mono", ui-monospace, Menlo, monospace',
  'system-mono': 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
};

export const SETTINGS_PREFS_STORAGE_KEY = 'conduit.settings.prefs.v1';

export function clampFontSize(value: unknown, min: number, max: number, fallback: number): number {
  const n = typeof value === 'number' ? value : Number(value);
  if (!Number.isFinite(n)) return fallback;
  return Math.min(max, Math.max(min, n));
}

export function applyAppearancePrefs(prefs: Partial<AppearanceTypographyPrefs>): void {
  if (typeof document === 'undefined') return;
  const root = document.documentElement;
  const scale: UIScalePreset =
    prefs.uiScale && prefs.uiScale in UI_SCALE_PX ? prefs.uiScale : DEFAULT_APPEARANCE_PREFS.uiScale;
  const chatPx = clampFontSize(prefs.chatFontSize, 12, 18, DEFAULT_APPEARANCE_PREFS.chatFontSize);
  const codePx = clampFontSize(prefs.codeFontSize, 11, 16, DEFAULT_APPEARANCE_PREFS.codeFontSize);
  const uiFont: UIFontPreset =
    prefs.uiFontFamily && prefs.uiFontFamily in UI_FONT_STACKS
      ? prefs.uiFontFamily
      : DEFAULT_APPEARANCE_PREFS.uiFontFamily;
  const codeFont: CodeFontPreset =
    prefs.codeFontFamily && prefs.codeFontFamily in CODE_FONT_STACKS
      ? prefs.codeFontFamily
      : DEFAULT_APPEARANCE_PREFS.codeFontFamily;

  root.style.fontSize = `${UI_SCALE_PX[scale]}px`;
  root.style.setProperty('--conduit-chat-font-size', `${chatPx}px`);
  root.style.setProperty('--conduit-code-font-size', `${codePx}px`);
  root.style.setProperty('--font-sans', UI_FONT_STACKS[uiFont]);
  root.style.setProperty('--font-mono', CODE_FONT_STACKS[codeFont]);
}

export function applyStoredAppearancePrefs(): void {
  if (typeof window === 'undefined') return;
  try {
    const raw = window.localStorage.getItem(SETTINGS_PREFS_STORAGE_KEY);
    if (!raw) {
      applyAppearancePrefs(DEFAULT_APPEARANCE_PREFS);
      return;
    }
    const parsed = JSON.parse(raw) as Partial<AppearanceTypographyPrefs>;
    applyAppearancePrefs(parsed);
  } catch {
    applyAppearancePrefs(DEFAULT_APPEARANCE_PREFS);
  }
}
