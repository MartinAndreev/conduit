import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type {
  UpdateVoiceConfigPayload,
  VoiceDownloadJobDTO,
  VoiceStatusDTO,
  VoiceTranscribeResultDTO,
} from './types';

export function useVoiceMutations(transport: DaemonTransport | null | undefined) {
  const queryClient = useQueryClient();
  const invalidate = () =>
    queryClient.invalidateQueries({ queryKey: daemonKeys.voiceStatus() });

  const updateConfig = useMutation({
    mutationFn: (payload: UpdateVoiceConfigPayload) => {
      if (!transport) throw new Error('Daemon unavailable');
      return transport.request<VoiceStatusDTO>('PUT', '/api/v1/voice/config', payload);
    },
    onSuccess: (data) => {
      queryClient.setQueryData(daemonKeys.voiceStatus(), data);
    },
  });

  const downloadModel = useMutation({
    mutationFn: (modelId: string) => {
      if (!transport) throw new Error('Daemon unavailable');
      return transport.request<VoiceDownloadJobDTO>('POST', '/api/v1/voice/models/download', {
        model_id: modelId,
      });
    },
    onSuccess: () => void invalidate(),
  });

  const moveStorage = useMutation({
    mutationFn: (modelsDir: string) => {
      if (!transport) throw new Error('Daemon unavailable');
      return transport.request<VoiceStatusDTO>('POST', '/api/v1/voice/storage/move', {
        models_dir: modelsDir,
      });
    },
    onSuccess: (data) => {
      queryClient.setQueryData(daemonKeys.voiceStatus(), data);
    },
  });

  const deleteModel = useMutation({
    mutationFn: (modelId: string) => {
      if (!transport) throw new Error('Daemon unavailable');
      return transport.request<VoiceStatusDTO>(
        'DELETE',
        `/api/v1/voice/models/${encodeURIComponent(modelId)}`,
      );
    },
    onSuccess: (data) => {
      queryClient.setQueryData(daemonKeys.voiceStatus(), data);
    },
  });

  const setMuted = useMutation({
    mutationFn: (muted: boolean) => {
      if (!transport) throw new Error('Daemon unavailable');
      return transport.request<VoiceStatusDTO>('POST', '/api/v1/voice/mute', { muted });
    },
    onSuccess: (data) => {
      queryClient.setQueryData(daemonKeys.voiceStatus(), data);
    },
  });

  const stopSpeaking = useMutation({
    mutationFn: () => {
      if (!transport) throw new Error('Daemon unavailable');
      return transport.request<{ stopped: boolean; cleared: number }>('POST', '/api/v1/voice/stop');
    },
    onSuccess: () => void invalidate(),
  });

  const testVoice = useMutation({
    mutationFn: (payload: { text?: string; language?: string; voice?: string }) => {
      if (!transport) throw new Error('Daemon unavailable');
      return transport.request<{ utterance_id?: string; status: string }>('POST', '/api/v1/voice/test', payload);
    },
    onSuccess: () => void invalidate(),
  });

  const startLocalRecord = useMutation({
    mutationFn: () => {
      if (!transport) throw new Error('Daemon unavailable');
      return transport.request<{ recording: boolean }>('POST', '/api/v1/voice/record/start');
    },
    onSuccess: () => void invalidate(),
  });

  const stopLocalRecord = useMutation({
    mutationFn: (language?: string) => {
      if (!transport) throw new Error('Daemon unavailable');
      const qs = language ? `?language=${encodeURIComponent(language)}` : '';
      return transport.request<VoiceTranscribeResultDTO>('POST', `/api/v1/voice/record/stop${qs}`);
    },
    onSuccess: () => void invalidate(),
  });

  const transcribeBase64 = useMutation({
    mutationFn: (payload: { audio_base64: string; language?: string }) => {
      if (!transport) throw new Error('Daemon unavailable');
      return transport.request<VoiceTranscribeResultDTO>('POST', '/api/v1/voice/transcribe', payload);
    },
  });

  return {
    updateConfig,
    downloadModel,
    moveStorage,
    deleteModel,
    setMuted,
    stopSpeaking,
    testVoice,
    startLocalRecord,
    stopLocalRecord,
    transcribeBase64,
  };
}
