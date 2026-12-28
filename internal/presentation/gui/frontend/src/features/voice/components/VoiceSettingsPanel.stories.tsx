import type { Meta, StoryObj } from '@storybook/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { mockBots } from '@/shared/test/mock-data';
import { VoiceSettingsPanel } from './VoiceSettingsPanel';
import type { VoiceStatusDTO } from '../api/types';

const enabledSample: VoiceStatusDTO = {
  experimental: true,
  config: {
    enabled: true,
    muted: false,
    language: 'auto',
    stt_model: 'whisper-large-v3',
    tts_model_bg: 'vits-coqui-bg-cv',
    tts_model_en: 'kokoro-en-v0_19',
    audio_target: 'auto',
    speech_rate: 1.0,
    models_dir: '/Volumes/ExternalSSD/conduit-voice',
    allow_all_bots: false,
    allowed_bots: { assistant: true, reviewer: true },
    bot_voices: { assistant: '0' },
  },
  storage: {
    default_dir: '/Users/demo/.conduit/voice',
    active_dir: '/Volumes/ExternalSSD/conduit-voice',
    custom: true,
    available: true,
  },
  sidecar: {
    binary_found: true,
    binary_path: '~/.conduit/voice/bin/conduit-voice-sidecar',
    running: true,
    audio_backend: 'malgo (miniaudio)',
    malgo_supported: true,
    sherpa_available: true,
  },
  recording: false,
  speaking: false,
  queue_depth: 0,
  queue: [],
  models: [
    {
      id: 'sherpa-onnx-runtime',
      name: 'sherpa-onnx Runtime (darwin/arm64)',
      kind: 'runtime',
      engine: 'sherpa-onnx',
      languages: ['all'],
      size_mb: 42,
      description: 'Cross-platform ONNX Runtime speech binaries.',
      download_url: 'https://example.invalid/runtime.tar.bz2',
      archive_type: 'tar.bz2',
      recommended: true,
      installed: true,
    },
    {
      id: 'parakeet-tdt-0.6b-v3-int8',
      name: 'Parakeet TDT v3 (0.6B INT8)',
      kind: 'stt',
      engine: 'nemo_transducer',
      languages: ['bg', 'en'],
      size_mb: 640,
      description: 'Multilingual ASR incl. Bulgarian & English.',
      download_url: 'https://example.invalid/parakeet.tar.bz2',
      archive_type: 'tar.bz2',
      recommended: true,
      installed: false,
    },
  ],
  downloads: [],
  updated_at: '2026-12-26T12:00:00Z',
};

const meta: Meta<typeof VoiceSettingsPanel> = {
  title: 'Features/Voice/VoiceSettingsPanel',
  component: VoiceSettingsPanel,
  decorators: [
    (Story) => {
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      return (
        <QueryClientProvider client={qc}>
          <div className="max-w-2xl p-6 bg-background text-foreground">
            <Story />
          </div>
        </QueryClientProvider>
      );
    },
  ],
};

export default meta;
type Story = StoryObj<typeof VoiceSettingsPanel>;

export const DisabledDefault: Story = {
  args: {
    bots: mockBots,
  },
};

export const EnabledReady: Story = {
  args: {
    bots: mockBots,
    initialStatus: enabledSample,
  },
};

export const ExternalDriveUnmounted: Story = {
  args: {
    bots: mockBots,
    initialStatus: {
      ...enabledSample,
      storage: {
        default_dir: '/Users/demo/.conduit/voice',
        active_dir: '/Volumes/ExternalSSD/conduit-voice',
        custom: true,
        available: false,
        warning:
          'External volume "ExternalSSD" is not currently mounted. Reconnect the drive or switch storage directory.',
      },
    },
  },
};
