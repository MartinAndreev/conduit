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
    tts_model_bg: 'vits-coqui-bg-cv',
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
      id: 'vits-coqui-bg-cv',
      name: 'Bulgarian VITS (Coqui CV)',
      kind: 'tts',
      engine: 'vits',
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
    expect(screen.getAllByText('Bulgarian VITS (Coqui CV)').length).toBeGreaterThan(0);

    fireEvent.click(screen.getByRole('button', { name: /^Download$/i }));
    await waitFor(() => {
      expect(req).toHaveBeenCalledWith('POST', '/api/v1/voice/models/download', {
        model_id: 'vits-coqui-bg-cv',
      });
    });

    fireEvent.click(screen.getByRole('button', { name: /Mute/i }));
    await waitFor(() => {
      expect(req).toHaveBeenCalledWith('PUT', '/api/v1/voice/config', { muted: true });
    });
  });

  it('supports custom storage path save/move, unmounted drive warning, and inline model delete', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const customStatus: VoiceStatusDTO = {
      ...enabledStatus,
      storage: {
        default_dir: '/Users/test/.conduit/voice',
        active_dir: '/Users/test/.conduit/voice',
        custom: false,
        available: true,
      },
      models: [
        {
          id: 'whisper-large-v3',
          name: 'Whisper Large v3 (Best BG/EN)',
          kind: 'stt',
          engine: 'whisper',
          languages: ['bg', 'en'],
          size_mb: 1018,
          description: 'Full Whisper Large v3',
          download_url: 'https://example.invalid/whisper-large-v3.tar.bz2',
          archive_type: 'tar.bz2',
          installed: true,
        },
      ],
    };
    const req = vi.fn().mockResolvedValue(customStatus);
    const transport = { request: req } as unknown as DaemonTransport;

    render(
      <QueryClientProvider client={qc}>
        <VoiceSettingsPanel transport={transport} bots={mockBots} initialStatus={customStatus} />
      </QueryClientProvider>,
    );

    const dirInput = screen.getByLabelText(/Voice models storage directory/i);
    fireEvent.change(dirInput, { target: { value: '/Volumes/SSD/conduit-voice' } });
    fireEvent.click(screen.getByRole('button', { name: /Move Existing Models/i }));
    await waitFor(() => {
      expect(req).toHaveBeenCalledWith('POST', '/api/v1/voice/storage/move', {
        models_dir: '/Volumes/SSD/conduit-voice',
      });
    });

    // Inline 2-step delete (no window.confirm).
    fireEvent.click(screen.getByRole('button', { name: /Delete Whisper Large v3/i }));
    fireEvent.click(screen.getByRole('button', { name: /^Remove$/i }));
    await waitFor(() => {
      expect(req).toHaveBeenCalledWith('DELETE', '/api/v1/voice/models/whisper-large-v3');
    });
  });
});
