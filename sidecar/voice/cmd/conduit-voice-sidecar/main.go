// Command conduit-voice-sidecar is Conduit's optional, cross-platform
// sherpa-onnx + malgo speech sidecar (CON-29). It runs as an isolated loopback
// child process only when Experimental Voice Mode is enabled so the main Go
// daemon and Wails desktop GUI remain free of CGo/ONNX/audio dependencies.
package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/MartinAndreev/conduit/sidecar/voice/internal/audio"
	"github.com/MartinAndreev/conduit/sidecar/voice/internal/engine"
	"github.com/MartinAndreev/conduit/sidecar/voice/internal/wav"
)

func main() {
	home, _ := os.UserHomeDir()
	defaultDataDir := filepath.Join(home, ".conduit", "voice")

	listenAddr := flag.String("listen", "127.0.0.1:0", "loopback listen address")
	dataDir := flag.String("data-dir", defaultDataDir, "voice models and runtime directory")
	spike := flag.Bool("spike", false, "run Phase 1 cross-OS spike (record mic -> STT -> TTS playback)")
	spikeSeconds := flag.Int("spike-seconds", 4, "recording duration for --spike mode")
	spikeSTT := flag.String("stt-model", "parakeet-tdt-0.6b-v3-int8", "STT model id for --spike mode")
	spikeTTS := flag.String("tts-model", "vits-piper-bg_BG-dimitar-medium", "TTS model id for --spike mode")
	spikeLang := flag.String("lang", "bg", "language hint for --spike mode")
	flag.Parse()

	audioIO, err := audio.NewPlatformIO()
	if err != nil {
		fmt.Fprintf(os.Stderr, "conduit-voice-sidecar: audio init failed: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = audioIO.Close() }()

	eng := &engine.SherpaEngine{DataDir: *dataDir}

	if *spike {
		if err := runSpike(context.Background(), audioIO, eng, *spikeSeconds, *spikeSTT, *spikeTTS, *spikeLang); err != nil {
			fmt.Fprintf(os.Stderr, "spike failed: %v\n", err)
			os.Exit(1)
		}
		return
	}

	token := generateToken()
	ln, err := net.Listen("tcp", *listenAddr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "conduit-voice-sidecar: listen %s: %v\n", *listenAddr, err)
		os.Exit(1)
	}
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); !ok || !tcpAddr.IP.IsLoopback() {
		_ = ln.Close()
		fmt.Fprintln(os.Stderr, "conduit-voice-sidecar: refusing non-loopback bind")
		os.Exit(1)
	}

	mux := http.NewServeMux()
	auth := func(next http.HandlerFunc) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			next(w, r)
		})
	}

	mux.Handle("GET /health", auth(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":           "ok",
			"audio_backend":    audioIO.BackendName(),
			"malgo_supported":  audioIO.MalgoSupported(),
			"sherpa_available": eng.Available(),
			"data_dir":         *dataDir,
		})
	}))

	mux.Handle("POST /v1/transcribe", auth(func(w http.ResponseWriter, r *http.Request) {
		wavBytes, err := io.ReadAll(io.LimitReader(r.Body, 16*1024*1024+1))
		if err != nil || len(wavBytes) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "empty audio payload"})
			return
		}
		modelID := strings.TrimSpace(r.URL.Query().Get("model"))
		if modelID == "" {
			modelID = "parakeet-tdt-0.6b-v3-int8"
		}
		lang := strings.TrimSpace(r.URL.Query().Get("language"))
		start := time.Now()
		text, err := eng.Transcribe(r.Context(), wavBytes, modelID, lang)
		if err != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"text":        text,
			"language":    lang,
			"model_id":    modelID,
			"duration_ms": time.Since(start).Milliseconds(),
		})
	}))

	mux.Handle("POST /v1/synthesize", auth(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Text       string  `json:"text"`
			ModelID    string  `json:"model_id"`
			Voice      string  `json:"voice"`
			SpeechRate float64 `json:"speech_rate"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
			return
		}
		wavBytes, err := eng.Synthesize(r.Context(), req.Text, req.ModelID, req.Voice, req.SpeechRate)
		if err != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		if parsed, err := wav.DecodePCM(wavBytes); err == nil {
			w.Header().Set("X-Conduit-Duration-MS", fmt.Sprintf("%d", parsed.Duration().Milliseconds()))
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(wavBytes)
	}))

	mux.Handle("POST /v1/record/start", auth(func(w http.ResponseWriter, r *http.Request) {
		if err := audioIO.StartCapture(r.Context()); err != nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"recording": true})
	}))

	mux.Handle("POST /v1/record/stop", auth(func(w http.ResponseWriter, r *http.Request) {
		wavBytes, err := audioIO.StopCapture()
		if err != nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(wavBytes)
	}))

	mux.Handle("POST /v1/play", auth(func(w http.ResponseWriter, r *http.Request) {
		wavBytes, err := io.ReadAll(io.LimitReader(r.Body, 32*1024*1024))
		if err != nil || len(wavBytes) < 44 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid WAV payload"})
			return
		}
		if err := audioIO.PlayWAV(r.Context(), wavBytes); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"played": true})
	}))

	mux.Handle("POST /v1/stop", auth(func(w http.ResponseWriter, _ *http.Request) {
		_ = audioIO.StopPlayback()
		writeJSON(w, http.StatusOK, map[string]any{"stopped": true})
	}))

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	// Ready handshake read by Conduit daemon's SidecarManager.
	fmt.Printf("conduit-voice-sidecar ready url=http://%s token=%s\n", ln.Addr().String(), token)
	_ = os.Stdout.Sync()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(os.Stderr, "conduit-voice-sidecar: serve error: %v\n", err)
		os.Exit(1)
	}
}

func runSpike(ctx context.Context, audioIO audio.IO, eng *engine.SherpaEngine, seconds int, sttModel, ttsModel, lang string) error {
	fmt.Printf("[Spike] Backend: %s (malgo=%v) | STT=%s | TTS=%s | Lang=%s\n",
		audioIO.BackendName(), audioIO.MalgoSupported(), sttModel, ttsModel, lang)
	fmt.Printf("[Spike] Recording microphone for %d seconds — speak now...\n", seconds)
	if err := audioIO.StartCapture(ctx); err != nil {
		return err
	}
	time.Sleep(time.Duration(seconds) * time.Second)
	wavBytes, err := audioIO.StopCapture()
	if err != nil {
		return err
	}
	t0 := time.Now()
	text, err := eng.Transcribe(ctx, wavBytes, sttModel, lang)
	if err != nil {
		return err
	}
	fmt.Printf("[Spike] Transcribed in %dms: %q\n", time.Since(t0).Milliseconds(), text)
	if strings.TrimSpace(text) == "" {
		return nil
	}
	t1 := time.Now()
	replyWAV, err := eng.Synthesize(ctx, text, ttsModel, "", 1.0)
	if err != nil {
		return err
	}
	fmt.Printf("[Spike] Synthesized in %dms (%d bytes WAV) — playing back...\n", time.Since(t1).Milliseconds(), len(replyWAV))
	return audioIO.PlayWAV(ctx, replyWAV)
}

func generateToken() string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
