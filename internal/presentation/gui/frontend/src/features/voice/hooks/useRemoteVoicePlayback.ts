import { useCallback, useEffect, useRef } from 'react';
import type { DaemonTransport } from '@/shared/api/http';
import type { DaemonEnvelope } from '@/shared/api/types';

interface UtteranceReadyPayload {
  id?: string;
  audio_url?: string;
  target?: string;
}

/**
 * Plays synthesized TTS utterances locally inside `<audio>` when running on a
 * remote client (Tailscale Mobile PWA) or when `audio_target === 'remote'`,
 * respecting global stop events and acknowledging completion back to the daemon.
 */
export function useRemoteVoicePlayback(
  transport: DaemonTransport | null | undefined,
  isRemoteMode: boolean,
) {
  const audioRef = useRef<HTMLAudioElement | null>(null);
  const objectURLRef = useRef<string | null>(null);

  const stopCurrent = useCallback(() => {
    if (audioRef.current) {
      try {
        audioRef.current.pause();
        audioRef.current.src = '';
      } catch {
        // ignore audio teardown errors
      }
      audioRef.current = null;
    }
    if (objectURLRef.current) {
      URL.revokeObjectURL(objectURLRef.current);
      objectURLRef.current = null;
    }
  }, []);

  useEffect(() => stopCurrent, [stopCurrent]);

  const handleVoiceEvent = useCallback(
    (env: DaemonEnvelope) => {
      if (!transport) return;
      if (env.kind === 'voice.stopped') {
        stopCurrent();
        return;
      }
      if (env.kind !== 'voice.utterance_ready') return;
      const payload = (env.payload ?? {}) as UtteranceReadyPayload;
      if (!payload.id || !payload.audio_url) return;
      if (!isRemoteMode && payload.target !== 'remote') return;

      const utteranceId = payload.id;
      const audioURL = payload.audio_url;

      void (async () => {
        try {
          stopCurrent();
          const blob = await transport.fetchBlob(audioURL);
          const url = URL.createObjectURL(blob);
          objectURLRef.current = url;
          const el = new Audio(url);
          audioRef.current = el;
          const ack = () => {
            stopCurrent();
            void transport.request('POST', `/api/v1/voice/utterances/${encodeURIComponent(utteranceId)}/ack`).catch(() => {});
          };
          el.onended = ack;
          el.onerror = ack;
          await el.play().catch(ack);
        } catch {
          void transport.request('POST', `/api/v1/voice/utterances/${encodeURIComponent(utteranceId)}/ack`).catch(() => {});
        }
      })();
    },
    [isRemoteMode, stopCurrent, transport],
  );

  return { handleVoiceEvent, stopCurrent };
}
