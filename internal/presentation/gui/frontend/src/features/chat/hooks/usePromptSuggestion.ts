import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { DaemonTransport } from '@/shared/api/http';
import type { ChatMessageDTO } from '@/shared/api/types';
import { createChatCommands } from '../api/commands';

export interface UsePromptSuggestionOptions {
  transport?: DaemonTransport | null;
  conversationId?: string;
  messages: ChatMessageDTO[];
  isGenerating: boolean;
  disabled?: boolean;
}

export function usePromptSuggestion({
  transport,
  conversationId,
  messages,
  isGenerating,
  disabled = false,
}: UsePromptSuggestionOptions) {
  const [suggestion, setSuggestion] = useState('');
  const lastRequestedKeyRef = useRef('');
  const commands = useMemo(() => (transport ? createChatCommands(transport) : null), [transport]);

  // Identify the latest non-system message so system notices don't suppress or thrash suggestions.
  const latestRelevantMessage = useMemo(() => {
    for (let i = messages.length - 1; i >= 0; i -= 1) {
      const m = messages[i];
      if (m.author_kind !== 'system') {
        return m;
      }
    }
    return null;
  }, [messages]);

  const dismiss = useCallback(() => {
    setSuggestion('');
  }, []);

  useEffect(() => {
    if (!commands || !conversationId || disabled || isGenerating || !latestRelevantMessage) {
      setSuggestion('');
      return;
    }
    // Only suggest after a bot reply (not right after the user sent a message).
    if (latestRelevantMessage.author_kind !== 'bot') {
      setSuggestion('');
      return;
    }
    const fetchKey = `${conversationId}|${latestRelevantMessage.id}`;
    if (lastRequestedKeyRef.current === fetchKey) {
      return;
    }

    let cancelled = false;
    const timer = window.setTimeout(() => {
      if (cancelled) return;
      lastRequestedKeyRef.current = fetchKey;
      void commands
        .suggestNextPrompt(conversationId)
        .then((res) => {
          if (cancelled) return;
          const next = (res?.suggestion ?? '').trim();
          setSuggestion(next);
        })
        .catch(() => {
          if (!cancelled) {
            setSuggestion('');
          }
        });
    }, 650);

    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [commands, conversationId, disabled, isGenerating, latestRelevantMessage]);

  return { suggestion, dismiss };
}
