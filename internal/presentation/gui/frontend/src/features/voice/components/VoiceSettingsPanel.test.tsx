import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { mockBots } from '@/shared/test/mock-data';
import type { DaemonTransport } from '@/shared/api/http';
import { VoiceSettingsPanel } from './VoiceSettingsPanel';
import type { VoiceStatusDTO } from '../api/types';

const enabledStatus: VoiceStatusDTO = {
  experimental: true,
  config: {
    enabled: true,
    muted: false,
    language: 'auto',
    stt_model: 'parakeet-tdt-0.6b-v3-int8',
    tts_model_bg: 'vits-piper-bg_BG-dimitar-medium',
    tts_model_en: 'kokoro-en-v0_19',
    audio_target: 'auto',
    speech_rate: 1.0,
    allow_all_bots: false,
    allowed_bots: { assistant: true },
    bot_voices: {},
  },
  sidecar: {
    binary_found: true,
    running: true,
    malgo_supported: true,
    sherpa_available: true,
  },
  recording: false,
  speaking: false,
  queue_depth: 0,
  queue: [],
  models: [
    {
      id: 'vits-piper-bg_BG-dimitar-medium',
      name: 'Piper Bulgarian (Dimitar Medium)',
      kind: 'tts',
      engine: 'piper_vits',
      languages: ['bg'],
      size_mb: 63,
      description: 'Bulgarian VITS voice',
      download_url: 'https://example.invalid/piper.tar.bz2',
      archive_type: 'tar.bz2',
      installed: false,
    },
  ],
  downloads: [],
  updated_at: '2026-12-26T12:00:00Z',
};

describe('VoiceSettingsPanel (CON-29)', () => {
  it('hides model & per-bot controls when Experimental Voice Mode is disabled by default', () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <VoiceSettingsPanel bots={mockBots} />
      </QueryClientProvider>,
    );

    expect(screen.getByText('Experimental')).toBeInTheDocument();
    expect(screen.getByRole('switch', { name: /Enable Experimental Voice Mode/i })).not.toBeChecked();
    expect(screen.queryByText('Test Voice Output')).not.toBeInTheDocument();
  });

  it('shows model downloads, test button, mute, and per-bot permissions when enabled', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const req = vi.fn().mockResolvedValue(enabledStatus);
    const transport = { request: req } as unknown as DaemonTransport;

    render(
      <QueryClientProvider client={qc}>
        <VoiceSettingsPanel transport={transport} bots={mockBots} initialStatus={enabledStatus} />
      </QueryClientProvider>,
    );

    expect(screen.getByText('Test Voice Output')).toBeInTheDocument();
    expect(screen.getByText('Piper Bulgarian (Dimitar Medium)')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Download/i }));
    await waitFor(() => {
      expect(req).toHaveBeenCalledWith('POST', '/api/v1/voice/models/download', {
        model_id: 'vits-piper-bg_BG-dimitar-medium',
      });
    });

    fireEvent.click(screen.getByRole('button', { name: /Mute/i }));
    await waitFor(() => {
      expect(req).toHaveBeenCalledWith('PUT', '/api/v1/voice/config', { muted: true });
    });
  });
});
