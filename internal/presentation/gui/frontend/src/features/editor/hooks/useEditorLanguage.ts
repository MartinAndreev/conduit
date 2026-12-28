import { useCallback, useEffect, useState, type RefObject } from 'react';
import type { EditorView } from '@codemirror/view';
import type { LanguageProblem, LanguageSlot } from '@/shared/lib/code-languages';
import { onPluginLanguagesChange, resolveEditorLanguage } from '../plugins/registry';

/**
 * Keeps the language of an open editor up to date: it loads the one for the file, and follows plugins that come and go.
 * Call it after the effect that makes the editor.
 */
export function useEditorLanguage(
  viewRef: RefObject<EditorView | null>,
  slotRef: RefObject<LanguageSlot>,
  filePath: string,
  language?: string,
) {
  const [state, setState] = useState<{ problem: LanguageProblem | null; languageName: string }>({
    problem: null,
    languageName: '',
  });

  useEffect(() => {
    const follow = () => {
      if (!viewRef.current) return;
      const found = resolveEditorLanguage(language, filePath);
      slotRef.current.show(viewRef.current, found, (problem) => setState({ problem, languageName: found?.name ?? '' }));
    };
    follow();
    const unsubscribe = onPluginLanguagesChange(follow);
    return () => {
      unsubscribe();
      setState({ problem: null, languageName: '' });
    };
  }, [viewRef, slotRef, filePath, language]);

  const dismissProblem = useCallback(() => setState((current) => ({ ...current, problem: null })), []);
  return { ...state, dismissProblem };
}
