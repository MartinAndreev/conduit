export type VoiceSTTModelID =
  | 'parakeet-tdt-0.6b-v3-int8'
  | 'whisper-small'
  | 'whisper-turbo'
  | 'whisper-medium'
  | 'whisper-large-v3';

export type VoiceTTSModelID =
  | 'vits-coqui-bg-cv'
  | 'kokoro-en-v0_19'
  | 'kokoro-multi-lang-v1_1';

export type VoiceAudioTarget = 'auto' | 'local' | 'remote';

export interface VoiceConfigDTO {
  enabled: boolean;
  muted: boolean;
  language: 'auto' | 'bg' | 'en';
  stt_model: VoiceSTTModelID;
  tts_model_bg: VoiceTTSModelID;
  tts_model_en: VoiceTTSModelID;
  audio_target: VoiceAudioTarget;
  speech_rate: number;
  models_dir?: string;
  sidecar_binary_path?: string;
  allow_all_bots: boolean;
  allowed_bots: Record<string, boolean>;
  bot_voices: Record<string, string>;
}

export interface VoiceModelSpecDTO {
  id: string;
  name: string;
  kind: 'runtime' | 'stt' | 'tts';
  engine: string;
  languages: string[];
  size_mb: number;
  description: string;
  download_url: string;
  archive_type: string;
  recommended?: boolean;
  installed: boolean;
  install_path?: string;
}

export interface VoiceDownloadJobDTO {
  model_id: string;
  status: 'downloading' | 'extracting' | 'completed' | 'failed';
  bytes_downloaded: number;
  total_bytes: number;
  percent: number;
  error?: string;
  updated_at: string;
}

export interface VoiceSidecarHealthDTO {
  binary_found: boolean;
  binary_path?: string;
  running: boolean;
  audio_backend?: string;
  malgo_supported: boolean;
  sherpa_available: boolean;
  last_error?: string;
}

export interface VoiceUtteranceDTO {
  id: string;
  bot_id: string;
  text: string;
  language: string;
  model_id: VoiceTTSModelID;
  voice?: string;
  target: VoiceAudioTarget;
  status: 'queued' | 'synthesizing' | 'playing' | 'completed' | 'cancelled' | 'failed';
  audio_url?: string;
  duration_ms?: number;
  error?: string;
  created_at: string;
}

export interface VoiceStorageInfoDTO {
  default_dir: string;
  active_dir: string;
  custom: boolean;
  available: boolean;
  warning?: string;
}

export interface VoiceStatusDTO {
  experimental: boolean;
  config: VoiceConfigDTO;
  storage?: VoiceStorageInfoDTO;
  sidecar: VoiceSidecarHealthDTO;
  recording: boolean;
  speaking: boolean;
  active_item?: VoiceUtteranceDTO | null;
  queue_depth: number;
  queue: VoiceUtteranceDTO[];
  last_error?: string;
  models: VoiceModelSpecDTO[];
  downloads: VoiceDownloadJobDTO[];
  updated_at: string;
}

export interface VoiceTranscribeResultDTO {
  text: string;
  language: string;
  model_id: VoiceSTTModelID;
  duration_ms: number;
}

export interface UpdateVoiceConfigPayload {
  enabled?: boolean;
  muted?: boolean;
  language?: 'auto' | 'bg' | 'en';
  stt_model?: VoiceSTTModelID;
  tts_model_bg?: VoiceTTSModelID;
  tts_model_en?: VoiceTTSModelID;
  audio_target?: VoiceAudioTarget;
  speech_rate?: number;
  models_dir?: string;
  sidecar_binary_path?: string;
  allow_all_bots?: boolean;
  allowed_bots?: Record<string, boolean>;
  bot_voices?: Record<string, string>;
}
