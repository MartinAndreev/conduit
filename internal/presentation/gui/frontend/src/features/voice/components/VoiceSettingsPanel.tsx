import { useEffect, useState } from 'react';
import {
  AlertTriangle,
  ArrowRightLeft,
  CheckCircle2,
  Download,
  FlaskConical,
  FolderOpen,
  HardDrive,
  Loader2,
  Mic,
  Play,
  RotateCcw,
  Square,
  Trash2,
  Volume2,
  VolumeX,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';
import { pushToast } from '@/shared/ui/toast';
import type { DaemonTransport } from '@/shared/api/http';
import type { EffectiveBotProfile } from '@/shared/api/types';
import { useVoiceStatus } from '../api/queries';
import { useVoiceMutations } from '../api/commands';
import type {
  VoiceAudioTarget,
  VoiceSTTModelID,
  VoiceStatusDTO,
  VoiceTTSModelID,
} from '../api/types';

export interface VoiceSettingsPanelProps {
  transport?: DaemonTransport | null;
  bots: EffectiveBotProfile[];
  initialStatus?: VoiceStatusDTO;
}

const DEFAULT_OFFLINE_STATUS: VoiceStatusDTO = {
  experimental: true,
  config: {
    enabled: false,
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
    binary_found: false,
    running: false,
    malgo_supported: false,
    sherpa_available: false,
  },
  recording: false,
  speaking: false,
  queue_depth: 0,
  queue: [],
  models: [],
  downloads: [],
  updated_at: '',
};

export function VoiceSettingsPanel({
  transport = null,
  bots,
  initialStatus,
}: VoiceSettingsPanelProps) {
  const statusQuery = useVoiceStatus(transport);
  const mutations = useVoiceMutations(transport);
  const [testPhrase, setTestPhrase] = useState('Здравей от експерименталния гласов режим на Conduit.');

  const status = statusQuery.data ?? initialStatus ?? DEFAULT_OFFLINE_STATUS;
  const cfg = status.config;
  const storage = status.storage;
  const storageAvailable = storage?.available ?? true;
  const activeStorageDir = storage?.active_dir || cfg.models_dir || '~/.conduit/voice';

  const [storageDraft, setStorageDraft] = useState(cfg.models_dir ?? '');
  const [pickingDir, setPickingDir] = useState(false);
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null);

  useEffect(() => {
    setStorageDraft(cfg.models_dir ?? '');
  }, [cfg.models_dir]);

  const hasNativePicker = Boolean(typeof window !== 'undefined' && window.go?.main?.App?.PickDirectory);
  const storageBusy = mutations.moveStorage.isPending || mutations.updateConfig.isPending;
  const disabledControls = !transport || mutations.updateConfig.isPending;

  const downloadsByModel = Object.fromEntries(status.downloads.map((d) => [d.model_id, d]));

  const handleBrowseStorageDir = async () => {
    const picker = typeof window !== 'undefined' ? window.go?.main?.App?.PickDirectory : undefined;
    if (!picker || pickingDir || storageBusy) return;
    setPickingDir(true);
    try {
      const picked = await picker();
      if (picked && picked.trim()) {
        setStorageDraft(picked.trim());
      }
    } catch (err) {
      pushToast({
        title: 'Failed to pick directory',
        description: err instanceof Error ? err.message : String(err),
        variant: 'error',
      });
    } finally {
      setPickingDir(false);
    }
  };

  const handleSaveStoragePath = async (targetDir: string) => {
    try {
      await mutations.updateConfig.mutateAsync({ models_dir: targetDir.trim() });
      pushToast({
        title: targetDir.trim() ? 'Updated voice models directory' : 'Reset to default voice directory',
        variant: 'success',
      });
    } catch (err) {
      pushToast({
        title: 'Failed to update storage directory',
        description: err instanceof Error ? err.message : String(err),
        variant: 'error',
      });
    }
  };

  const handleMoveStorage = async (targetDir: string) => {
    try {
      await mutations.moveStorage.mutateAsync(targetDir.trim());
      pushToast({
        title: 'Moved voice models successfully',
        description: targetDir.trim() || storage?.default_dir || '~/.conduit/voice',
        variant: 'success',
      });
    } catch (err) {
      pushToast({
        title: 'Failed to move voice models',
        description: err instanceof Error ? err.message : String(err),
        variant: 'error',
      });
    }
  };

  const handleDeleteModel = async (modelId: string, name: string) => {
    try {
      await mutations.deleteModel.mutateAsync(modelId);
      setConfirmDeleteId(null);
      pushToast({ title: `Removed ${name}`, variant: 'success' });
    } catch (err) {
      pushToast({
        title: `Failed to delete ${name}`,
        description: err instanceof Error ? err.message : String(err),
        variant: 'error',
      });
    }
  };

  const handleUpdate = async (patch: Parameters<typeof mutations.updateConfig.mutateAsync>[0]) => {
    try {
      await mutations.updateConfig.mutateAsync(patch);
    } catch (err) {
      pushToast({
        title: 'Failed to update voice settings',
        description: err instanceof Error ? err.message : String(err),
        variant: 'error',
      });
    }
  };

  const handleDownload = async (modelId: string, name: string) => {
    try {
      await mutations.downloadModel.mutateAsync(modelId);
      pushToast({ title: `Downloading ${name}…`, variant: 'info' });
    } catch (err) {
      pushToast({
        title: `Download failed for ${name}`,
        description: err instanceof Error ? err.message : String(err),
        variant: 'error',
      });
    }
  };

  const handleTestSpeak = async () => {
    try {
      await mutations.testVoice.mutateAsync({
        text: testPhrase.trim() || undefined,
        language: cfg.language,
      });
      pushToast({ title: 'Queued test voice utterance', variant: 'success' });
    } catch (err) {
      pushToast({
        title: 'Voice test failed',
        description: err instanceof Error ? err.message : String(err),
        variant: 'error',
      });
    }
  };

  const toggleBotPermission = (botId: string, allowed: boolean) => {
    const next = { ...(cfg.allowed_bots ?? {}), [botId]: allowed };
    void handleUpdate({ allowed_bots: next });
  };

  const updateBotVoice = (botId: string, voice: string) => {
    const next = { ...(cfg.bot_voices ?? {}) };
    if (voice.trim()) {
      next[botId] = voice.trim();
    } else {
      delete next[botId];
    }
    void handleUpdate({ bot_voices: next });
  };

  return (
    <div className="space-y-6">
      {/* Experimental Banner + Master Opt-In Toggle */}
      <section className="space-y-2">
        <div className="flex flex-wrap items-center gap-2">
          <Badge variant="warning" className="gap-1">
            <FlaskConical className="h-3 w-3" />
            <span>Experimental</span>
          </Badge>
          <span className="text-xs text-muted-foreground">
            Disabled by default — cross-platform sherpa-onnx speech sidecar (macOS, Windows, Linux)
          </span>
        </div>

        <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
          <div className="flex flex-col items-start gap-2.5 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
            <div className="min-w-0">
              <div className="text-xs font-medium text-foreground">Enable Experimental Voice Mode</div>
              <div className="mt-0.5 text-[11px] text-muted-foreground">
                Enables local STT dictation in Composer and the <code className="font-mono">conduit_speak</code> MCP tool. When off, the sidecar never starts and all voice controls stay hidden.
              </div>
            </div>
            <Switch
              checked={cfg.enabled}
              disabled={disabledControls}
              onCheckedChange={(checked) => void handleUpdate({ enabled: checked })}
              aria-label="Enable Experimental Voice Mode"
            />
          </div>

          {cfg.enabled && (
            <>
              <div className="flex flex-col items-start gap-2.5 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
                <div className="min-w-0">
                  <div className="text-xs font-medium text-foreground">Global Mute & Queue Control</div>
                  <div className="mt-0.5 text-[11px] text-muted-foreground">
                    {status.speaking
                      ? `Speaking now (${status.active_item?.bot_id || 'system'}) · ${status.queue_depth} queued`
                      : status.queue_depth > 0
                        ? `${status.queue_depth} utterances queued`
                        : 'Idle — serialized queue prevents overlapping voices'}
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <Button
                    type="button"
                    size="sm"
                    variant={cfg.muted ? 'destructive' : 'outline'}
                    disabled={disabledControls}
                    onClick={() => void handleUpdate({ muted: !cfg.muted })}
                  >
                    {cfg.muted ? <VolumeX className="h-3.5 w-3.5" /> : <Volume2 className="h-3.5 w-3.5" />}
                    <span>{cfg.muted ? 'Muted' : 'Mute'}</span>
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={!transport || (!status.speaking && status.queue_depth === 0)}
                    onClick={() => mutations.stopSpeaking.mutate()}
                  >
                    <Square className="h-3 w-3 fill-current" />
                    <span>Stop</span>
                  </Button>
                </div>
              </div>

              <div className="flex flex-col items-start gap-2.5 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
                <div className="min-w-0">
                  <div className="text-xs font-medium text-foreground">Speech Sidecar Status</div>
                  <div className="mt-0.5 text-[11px] text-muted-foreground">
                    {status.sidecar.binary_found
                      ? `${status.sidecar.binary_path || 'conduit-voice-sidecar'} · ${status.sidecar.audio_backend || (status.sidecar.malgo_supported ? 'malgo (miniaudio)' : 'ready')}`
                      : 'Sidecar binary not found — run scripts/build-voice-sidecar.sh once to compile the isolated malgo sidecar.'}
                  </div>
                  {(status.sidecar.last_error || status.last_error) && (
                    <div className="mt-1 font-mono text-[10.5px] text-rose-300">
                      {status.last_error || status.sidecar.last_error}
                    </div>
                  )}
                </div>
                <div className="flex flex-wrap items-center gap-1.5">
                  <Badge variant={status.sidecar.running ? 'success' : status.sidecar.binary_found ? 'secondary' : 'warning'}>
                    {status.sidecar.running ? 'Running' : status.sidecar.binary_found ? 'Ready (lazy)' : 'Not installed'}
                  </Badge>
                  <Badge variant={status.sidecar.sherpa_available ? 'success' : 'outline'}>
                    {status.sidecar.sherpa_available ? 'sherpa-onnx OK' : 'Runtime missing'}
                  </Badge>
                </div>
              </div>
            </>
          )}
        </div>
      </section>

      {cfg.enabled && (
        <>
          {/* Language, Routing & Models Selection */}
          <section className="space-y-2">
            <h2 className="text-xs font-medium text-muted-foreground">Speech Language, Routing & Models</h2>
            <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
              <div className="flex flex-col items-start gap-2.5 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
                <div className="min-w-0">
                  <div className="text-xs font-medium text-foreground">Language Mode</div>
                  <div className="mt-0.5 text-[11px] text-muted-foreground">
                    Auto-detect routes Bulgarian to Piper BG and English to Kokoro EN
                  </div>
                </div>
                <Select
                  value={cfg.language}
                  disabled={disabledControls}
                  onValueChange={(v) => void handleUpdate({ language: v as 'auto' | 'bg' | 'en' })}
                >
                  <SelectTrigger size="sm" aria-label="Voice language" className="w-44">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="auto">Auto (BG + EN)</SelectItem>
                    <SelectItem value="bg">Bulgarian (bg)</SelectItem>
                    <SelectItem value="en">English (en)</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div className="flex flex-col items-start gap-2.5 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
                <div className="min-w-0">
                  <div className="text-xs font-medium text-foreground">Audio Transport Target</div>
                  <div className="mt-0.5 text-[11px] text-muted-foreground">
                    Auto uses local malgo on desktop and streams audio to your phone when paired via Tailscale PWA
                  </div>
                </div>
                <Select
                  value={cfg.audio_target}
                  disabled={disabledControls}
                  onValueChange={(v) => void handleUpdate({ audio_target: v as VoiceAudioTarget })}
                >
                  <SelectTrigger size="sm" aria-label="Audio transport target" className="w-44">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="auto">Auto (Hybrid)</SelectItem>
                    <SelectItem value="local">Local Desktop (malgo)</SelectItem>
                    <SelectItem value="remote">Remote PWA (&lt;audio&gt;)</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div className="flex flex-col items-start gap-2.5 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
                <div className="min-w-0">
                  <div className="text-xs font-medium text-foreground">STT Model (Speech-to-Text)</div>
                  <div className="mt-0.5 text-[11px] text-muted-foreground">
                    Parakeet v3 is fast; Whisper Medium / Large v3 give much higher Bulgarian + mixed BG/EN accuracy
                  </div>
                </div>
                <Select
                  value={cfg.stt_model}
                  disabled={disabledControls}
                  onValueChange={(v) => void handleUpdate({ stt_model: v as VoiceSTTModelID })}
                >
                  <SelectTrigger size="sm" aria-label="STT model" className="w-60">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="parakeet-tdt-0.6b-v3-int8">Parakeet TDT v3 (0.6B INT8)</SelectItem>
                    <SelectItem value="whisper-small">Whisper Small (INT8)</SelectItem>
                    <SelectItem value="whisper-turbo">Whisper Turbo (INT8)</SelectItem>
                    <SelectItem value="whisper-medium">Whisper Medium (Full · ~1.8 GB)</SelectItem>
                    <SelectItem value="whisper-large-v3">Whisper Large v3 (Best BG/EN · ~1.0 GB)</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div className="flex flex-col items-start gap-2.5 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
                <div className="min-w-0">
                  <div className="text-xs font-medium text-foreground">Bulgarian TTS / English TTS</div>
                  <div className="mt-0.5 text-[11px] text-muted-foreground">
                    Piper for Bulgarian, Kokoro for English
                  </div>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <Select
                    value={cfg.tts_model_bg}
                    disabled={disabledControls}
                    onValueChange={(v) => void handleUpdate({ tts_model_bg: v as VoiceTTSModelID })}
                  >
                    <SelectTrigger size="sm" aria-label="Bulgarian TTS model" className="w-44">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="vits-coqui-bg-cv">Bulgarian VITS (Coqui CV)</SelectItem>
                    </SelectContent>
                  </Select>
                  <Select
                    value={cfg.tts_model_en}
                    disabled={disabledControls}
                    onValueChange={(v) => void handleUpdate({ tts_model_en: v as VoiceTTSModelID })}
                  >
                    <SelectTrigger size="sm" aria-label="English TTS model" className="w-44">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="kokoro-en-v0_19">Kokoro EN v0.19</SelectItem>
                      <SelectItem value="kokoro-multi-lang-v1_1">Kokoro Multi v1.1</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </div>

              {/* Test Voice Bar */}
              <div className="px-4 py-3 space-y-2">
                <div className="text-xs font-medium text-foreground">Test Voice Output</div>
                <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
                  <Input
                    value={testPhrase}
                    onChange={(e) => setTestPhrase(e.target.value)}
                    placeholder="Type a Bulgarian or English phrase to test TTS…"
                    aria-label="Test voice phrase"
                    className="h-8 flex-1 text-xs"
                  />
                  <Button
                    type="button"
                    size="sm"
                    disabled={!transport || mutations.testVoice.isPending}
                    onClick={() => void handleTestSpeak()}
                  >
                    {mutations.testVoice.isPending ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Play className="h-3.5 w-3.5" />
                    )}
                    <span>Test Voice</span>
                  </Button>
                </div>
              </div>
            </div>
          </section>

          {/* Models Storage Directory (Internal or External SSD) */}
          <section className="space-y-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h2 className="text-xs font-medium text-muted-foreground">Models Storage Directory</h2>
              <div className="flex items-center gap-1.5">
                {!storageAvailable ? (
                  <Badge variant="destructive" className="gap-1">
                    <AlertTriangle className="h-3 w-3" />
                    <span>Drive Unmounted</span>
                  </Badge>
                ) : storage?.custom ? (
                  <Badge variant="info" className="gap-1">
                    <HardDrive className="h-3 w-3" />
                    <span>Custom / External</span>
                  </Badge>
                ) : (
                  <Badge variant="secondary" className="gap-1">
                    <HardDrive className="h-3 w-3" />
                    <span>Default</span>
                  </Badge>
                )}
              </div>
            </div>

            <div className="rounded-xl border border-border bg-card p-4 space-y-3">
              <div className="space-y-1">
                <div className="text-xs font-medium text-foreground">
                  Where sherpa-onnx runtime & speech models are stored
                </div>
                <div className="text-[11px] text-muted-foreground">
                  Active: <code className="font-mono text-foreground/90 break-all">{activeStorageDir}</code>. Point this to an external SSD to keep large Whisper models off your internal disk.
                </div>
              </div>

              {!storageAvailable && storage?.warning && (
                <div className="flex flex-col gap-2 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-[11px] text-rose-200 sm:flex-row sm:items-center sm:justify-between">
                  <div className="flex items-start gap-2">
                    <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-rose-300" />
                    <span>{storage.warning}</span>
                  </div>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={!transport || storageBusy}
                    onClick={() => void handleSaveStoragePath('')}
                  >
                    <RotateCcw className="h-3 w-3" />
                    <span>Reset to Default</span>
                  </Button>
                </div>
              )}

              <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
                <Input
                  value={storageDraft}
                  onChange={(e) => setStorageDraft(e.target.value)}
                  placeholder={storage?.default_dir || '~/.conduit/voice (or /Volumes/ExternalSSD/conduit-voice)'}
                  aria-label="Voice models storage directory"
                  disabled={!transport || storageBusy}
                  className="h-8 flex-1 font-mono text-xs"
                />
                {hasNativePicker && (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={!transport || storageBusy || pickingDir}
                    onClick={() => void handleBrowseStorageDir()}
                  >
                    <FolderOpen className="h-3.5 w-3.5" />
                    <span>{pickingDir ? 'Opening…' : 'Browse…'}</span>
                  </Button>
                )}
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <Button
                  type="button"
                  size="sm"
                  variant="secondary"
                  disabled={!transport || storageBusy || storageDraft.trim() === (cfg.models_dir ?? '').trim()}
                  onClick={() => void handleSaveStoragePath(storageDraft)}
                >
                  <span>Save Path</span>
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={!transport || storageBusy || storageDraft.trim() === (cfg.models_dir ?? '').trim()}
                  onClick={() => void handleMoveStorage(storageDraft)}
                >
                  {mutations.moveStorage.isPending ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  ) : (
                    <ArrowRightLeft className="h-3.5 w-3.5" />
                  )}
                  <span>Move Existing Models</span>
                </Button>
                {(storage?.custom || Boolean(cfg.models_dir)) && (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    disabled={!transport || storageBusy}
                    onClick={() => void handleSaveStoragePath('')}
                  >
                    <RotateCcw className="h-3.5 w-3.5" />
                    <span>Reset to Default</span>
                  </Button>
                )}
              </div>
            </div>
          </section>

          {/* On-Demand Runtime & Model Downloads (grouped by Runtime / STT / TTS) */}
          {status.models.length > 0 && (() => {
            const missingRecommended = status.models.filter((m) => m.recommended && !m.installed);
            const missingMB = missingRecommended.reduce((acc, m) => acc + m.size_mb, 0);
            const modelGroups: Array<{
              kind: 'runtime' | 'stt' | 'tts';
              title: string;
              hint: string;
            }> = [
              {
                kind: 'runtime',
                title: '1. Runtime (Required)',
                hint: 'Core sherpa-onnx engine shared by dictation and speech output',
              },
              {
                kind: 'stt',
                title: '2. Speech-to-Text (Dictation)',
                hint: 'Pick one model for mic dictation — Parakeet v3 covers BG + EN',
              },
              {
                kind: 'tts',
                title: '3. Text-to-Speech (Agent Voices)',
                hint: 'Bulgarian VITS for BG + Kokoro for EN',
              },
            ];
            return (
              <section className="space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <h2 className="text-xs font-medium text-muted-foreground">
                      Runtime & On-Demand Models ({activeStorageDir})
                    </h2>
                    <p className="text-[11px] text-muted-foreground/80">
                      Recommended pack installs 1 Runtime + Parakeet STT + BG Voice + EN Voice.
                    </p>
                  </div>
                  {missingRecommended.length > 0 && (
                    <Button
                      type="button"
                      size="sm"
                      variant="secondary"
                      disabled={!transport || !storageAvailable}
                      onClick={() => {
                        for (const m of missingRecommended) {
                          void handleDownload(m.id, m.name);
                        }
                      }}
                    >
                      <Download className="h-3.5 w-3.5" />
                      <span>
                        Install Recommended Pack (~{missingMB} MB)
                      </span>
                    </Button>
                  )}
                </div>

                {modelGroups.map((group) => {
                  const items = status.models.filter((m) => m.kind === group.kind);
                  if (items.length === 0) return null;
                  return (
                    <div key={group.kind} className="space-y-1.5">
                      <div className="flex flex-wrap items-baseline justify-between gap-1 px-0.5">
                        <span className="text-[11px] font-semibold text-foreground/90">{group.title}</span>
                        <span className="text-[10.5px] text-muted-foreground">{group.hint}</span>
                      </div>
                      <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                        {items.map((model) => {
                          const dl = downloadsByModel[model.id];
                          const activeDL = dl && (dl.status === 'downloading' || dl.status === 'extracting');
                          const recLabel =
                            model.kind === 'runtime'
                              ? 'Required'
                              : model.kind === 'stt'
                                ? 'Recommended STT'
                                : model.languages.includes('bg')
                                  ? 'Recommended BG Voice'
                                  : 'Recommended EN Voice';
                          return (
                            <div
                              key={model.id}
                              className="flex flex-col items-start gap-2 px-4 py-3 sm:flex-row sm:items-center sm:justify-between"
                            >
                              <div className="min-w-0">
                                <div className="flex flex-wrap items-center gap-1.5">
                                  <span className="text-xs font-medium text-foreground">{model.name}</span>
                                  <span className="font-mono text-[10px] text-muted-foreground">
                                    ~{model.size_mb} MB
                                  </span>
                                  {model.recommended && (
                                    <Badge variant="secondary" className="text-[10px]">
                                      {recLabel}
                                    </Badge>
                                  )}
                                </div>
                                <div className="mt-0.5 text-[11px] text-muted-foreground">{model.description}</div>
                                {dl?.status === 'failed' && dl.error && (
                                  <div className="mt-1 font-mono text-[10px] text-rose-300">{dl.error}</div>
                                )}
                              </div>

                              <div className="shrink-0">
                                {activeDL ? (
                                  <Badge variant="info" className="gap-1.5 font-mono">
                                    <Loader2 className="h-3 w-3 animate-spin" />
                                    <span>
                                      {dl.status === 'extracting' ? 'Extracting…' : `${dl.percent}%`}
                                    </span>
                                  </Badge>
                                ) : model.installed ? (
                                  <div className="flex items-center gap-1.5">
                                    {confirmDeleteId === model.id ? (
                                      <>
                                        <Button
                                          type="button"
                                          size="sm"
                                          variant="destructive"
                                          disabled={!transport || mutations.deleteModel.isPending}
                                          onClick={() => void handleDeleteModel(model.id, model.name)}
                                        >
                                          <span>Remove</span>
                                        </Button>
                                        <Button
                                          type="button"
                                          size="sm"
                                          variant="ghost"
                                          disabled={mutations.deleteModel.isPending}
                                          onClick={() => setConfirmDeleteId(null)}
                                        >
                                          <span>Cancel</span>
                                        </Button>
                                      </>
                                    ) : (
                                      <>
                                        <Badge variant="success" className="gap-1">
                                          <CheckCircle2 className="h-3 w-3" />
                                          <span>Installed</span>
                                        </Badge>
                                        <Button
                                          type="button"
                                          size="sm"
                                          variant="ghost"
                                          disabled={!transport || !storageAvailable}
                                          aria-label={`Delete ${model.name}`}
                                          title={`Remove ${model.name} from disk`}
                                          onClick={() => setConfirmDeleteId(model.id)}
                                          className="px-1.5 text-muted-foreground hover:text-rose-300"
                                        >
                                          <Trash2 className="h-3.5 w-3.5" />
                                        </Button>
                                      </>
                                    )}
                                  </div>
                                ) : (
                                  <Button
                                    type="button"
                                    size="sm"
                                    variant="outline"
                                    disabled={!transport || !storageAvailable}
                                    onClick={() => void handleDownload(model.id, model.name)}
                                  >
                                    <Download className="h-3.5 w-3.5" />
                                    <span>Download</span>
                                  </Button>
                                )}
                              </div>
                            </div>
                          );
                        })}
                      </div>
                    </div>
                  );
                })}
              </section>
            );
          })()}

          {/* Per-Bot conduit_speak Permissions */}
          <section className="space-y-2">
            <h2 className="text-xs font-medium text-muted-foreground">
              Per-Bot <code className="font-mono">conduit_speak</code> Permissions
            </h2>
            <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
              <div className="flex items-center justify-between gap-4 px-4 py-3">
                <div className="min-w-0">
                  <div className="text-xs font-medium text-foreground">Allow all bots by default</div>
                  <div className="mt-0.5 text-[11px] text-muted-foreground">
                    When off, only explicitly enabled bots below may invoke <code className="font-mono">conduit_speak</code>
                  </div>
                </div>
                <Switch
                  checked={cfg.allow_all_bots}
                  disabled={disabledControls}
                  onCheckedChange={(v) => void handleUpdate({ allow_all_bots: v })}
                  aria-label="Allow all bots to speak"
                />
              </div>

              {bots.map((bot) => {
                const explicit = cfg.allowed_bots?.[bot.id];
                const allowed = cfg.allow_all_bots ? explicit !== false : Boolean(explicit);
                const voiceOverride = cfg.bot_voices?.[bot.id] ?? '';
                return (
                  <div
                    key={bot.id}
                    className="flex flex-col items-start gap-2 px-4 py-2.5 sm:flex-row sm:items-center sm:justify-between"
                  >
                    <div className="flex items-center gap-2 min-w-0">
                      <Mic className="h-3.5 w-3.5 text-violet-400 shrink-0" />
                      <span className="text-xs font-medium text-foreground truncate">{bot.name}</span>
                      <span className="font-mono text-[10.5px] text-muted-foreground">{bot.handle}</span>
                    </div>
                    <div className="flex items-center gap-2.5 w-full sm:w-auto">
                      <Input
                        value={voiceOverride}
                        onChange={(e) => updateBotVoice(bot.id, e.target.value)}
                        placeholder="Voice ID (optional)"
                        aria-label={`Voice override for ${bot.name}`}
                        disabled={disabledControls || !allowed}
                        className="h-7 w-36 text-[11px]"
                      />
                      <Switch
                        checked={allowed}
                        disabled={disabledControls}
                        onCheckedChange={(v) => toggleBotPermission(bot.id, v)}
                        aria-label={`Allow ${bot.name} to speak`}
                      />
                    </div>
                  </div>
                );
              })}
            </div>
          </section>
        </>
      )}
    </div>
  );
}
