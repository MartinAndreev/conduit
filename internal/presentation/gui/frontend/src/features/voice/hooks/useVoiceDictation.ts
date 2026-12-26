import { useCallback, useEffect, useRef, useState } from 'react';
import type { DaemonTransport } from '@/shared/api/http';
import { pushToast } from '@/shared/ui/toast';
import { useVoiceStatus } from '../api/queries';
import { useVoiceMutations } from '../api/commands';
import { encodePCM16WAV, uint8ToBase64 } from '../lib/wavEncoder';

export interface VoiceDictationController {
  enabled: boolean;
  recording: boolean;
  transcribing: boolean;
  speaking: boolean;
  muted: boolean;
  queueDepth: number;
  activeBotId?: string;
  toggleRecording: () => Promise<void>;
  toggleMute: () => void;
  stopSpeaking: () => void;
}

interface BrowserCaptureSession {
  stream: MediaStream;
  audioCtx: AudioContext;
  processor: ScriptProcessorNode;
  source: MediaStreamAudioSourceNode;
  chunks: Float32Array[];
  sampleRate: number;
}

/**
 * Hybrid voice dictation hook (CON-29):
 * - Local desktop with malgo sidecar: captures mic directly in sidecar via
 *   /api/v1/voice/record/start & /stop (avoids WebKitGTK getUserMedia issues).
 * - Remote PWA / browser fallback: captures via Web Audio API, encodes 16kHz
 *   mono PCM16 WAV in-browser, and uploads to /api/v1/voice/transcribe.
 */
export function useVoiceDictation(
  transport: DaemonTransport | null | undefined,
  onTranscript: (text: string) => void,
): VoiceDictationController {
  const statusQuery = useVoiceStatus(transport);
  const mutations = useVoiceMutations(transport);
  const [recording, setRecording] = useState(false);
  const [transcribing, setTranscribing] = useState(false);
  const modeRef = useRef<'local' | 'browser' | null>(null);
  const browserCapRef = useRef<BrowserCaptureSession | null>(null);

  const status = statusQuery.data;
  const enabled = Boolean(status?.config.enabled);

  const cleanupBrowserCapture = useCallback(() => {
    const cap = browserCapRef.current;
    browserCapRef.current = null;
    if (!cap) return;
    try {
      cap.processor.disconnect();
      cap.source.disconnect();
      cap.stream.getTracks().forEach((t) => t.stop());
      void cap.audioCtx.close();
    } catch {
      // ignore teardown errors
    }
  }, []);

  useEffect(() => cleanupBrowserCapture, [cleanupBrowserCapture]);

  const startBrowserCapture = useCallback(async () => {
    if (typeof navigator === 'undefined' || !navigator.mediaDevices?.getUserMedia) {
      throw new Error('Microphone access requires HTTPS or the local malgo voice sidecar.');
    }
    const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
    const AudioCtxCtor = window.AudioContext || (window as unknown as { webkitAudioContext: typeof AudioContext }).webkitAudioContext;
    const audioCtx = new AudioCtxCtor();
    const source = audioCtx.createMediaStreamSource(stream);
    const processor = audioCtx.createScriptProcessor(4096, 1, 1);
    const chunks: Float32Array[] = [];
    processor.onaudioprocess = (ev) => {
      const ch0 = ev.inputBuffer.getChannelData(0);
      chunks.push(new Float32Array(ch0));
    };
    source.connect(processor);
    processor.connect(audioCtx.destination);
    browserCapRef.current = {
      stream,
      audioCtx,
      processor,
      source,
      chunks,
      sampleRate: audioCtx.sampleRate,
    };
  }, []);

  const toggleRecording = useCallback(async () => {
    if (!transport || !enabled || transcribing) return;

    const isDesktopLocal =
      typeof window !== 'undefined' &&
      Boolean((window as unknown as { go?: { main?: { App?: unknown } } }).go?.main?.App);
    const shouldTryLocalMalgo =
      isDesktopLocal &&
      status?.config.audio_target !== 'remote' &&
      Boolean(status?.sidecar.binary_found) &&
      (!status?.sidecar.running || Boolean(status?.sidecar.malgo_supported));

    if (!recording) {
      try {
        if (shouldTryLocalMalgo) {
          try {
            await mutations.startLocalRecord.mutateAsync();
            modeRef.current = 'local';
          } catch (localErr) {
            const msg = localErr instanceof Error ? localErr.message : String(localErr);
            if (msg.includes('-tags malgo')) {
              await startBrowserCapture();
              modeRef.current = 'browser';
            } else {
              throw localErr;
            }
          }
        } else {
          await startBrowserCapture();
          modeRef.current = 'browser';
        }
        setRecording(true);
      } catch (err) {
        cleanupBrowserCapture();
        modeRef.current = null;
        setRecording(false);
        pushToast({
          title: 'Dictation unavailable',
          description: err instanceof Error ? err.message : String(err),
          variant: 'error',
        });
      }
      return;
    }

    // Stop recording & transcribe
    setRecording(false);
    setTranscribing(true);
    const activeMode = modeRef.current;
    modeRef.current = null;
    try {
      const lang = status?.config.language ?? 'auto';
      let resultText = '';
      if (activeMode === 'local') {
        const res = await mutations.stopLocalRecord.mutateAsync(lang);
        resultText = res.text;
      } else {
        const cap = browserCapRef.current;
        const chunks = cap?.chunks ?? [];
        const sampleRate = cap?.sampleRate ?? 16000;
        cleanupBrowserCapture();
        if (chunks.length === 0) {
          throw new Error('No microphone audio was captured.');
        }
        const wav = encodePCM16WAV(chunks, sampleRate, 16000);
        const res = await mutations.transcribeBase64.mutateAsync({
          audio_base64: uint8ToBase64(wav),
          language: lang,
        });
        resultText = res.text;
      }
      if (resultText.trim()) {
        onTranscript(resultText.trim());
      } else {
        pushToast({ title: 'No speech detected', variant: 'info' });
      }
    } catch (err) {
      pushToast({
        title: 'Transcription failed',
        description: err instanceof Error ? err.message : String(err),
        variant: 'error',
      });
    } finally {
      setTranscribing(false);
    }
  }, [
    cleanupBrowserCapture,
    enabled,
    mutations,
    onTranscript,
    recording,
    startBrowserCapture,
    status?.config.audio_target,
    status?.config.language,
    status?.sidecar.binary_found,
    status?.sidecar.malgo_supported,
    transcribing,
    transport,
  ]);

  return {
    enabled,
    recording,
    transcribing,
    speaking: Boolean(status?.speaking),
    muted: Boolean(status?.config.muted),
    queueDepth: status?.queue_depth ?? 0,
    activeBotId: status?.active_item?.bot_id,
    toggleRecording,
    toggleMute: () => {
      if (!transport || !enabled) return;
      mutations.setMuted.mutate(!status?.config.muted);
    },
    stopSpeaking: () => {
      if (!transport || !enabled) return;
      mutations.stopSpeaking.mutate();
    },
  };
}
