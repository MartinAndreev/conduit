package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	appvoice "github.com/MartinAndreev/conduit/internal/app/voice"
	domainvoice "github.com/MartinAndreev/conduit/internal/voice"
)

func registerVoiceControllers(s *Server, mux *http.ServeMux) {
	mux.Handle("GET /api/v1/voice/status", s.requireBearer(http.HandlerFunc(s.handleGetVoiceStatus)))
	mux.Handle("PUT /api/v1/voice/config", s.requireBearer(http.HandlerFunc(s.handleUpdateVoiceConfig)))
	mux.Handle("POST /api/v1/voice/storage/move", s.requireBearer(http.HandlerFunc(s.handleMoveVoiceStorage)))
	mux.Handle("POST /api/v1/voice/models/download", s.requireBearer(http.HandlerFunc(s.handleDownloadVoiceModel)))
	mux.Handle("DELETE /api/v1/voice/models/{modelId}", s.requireBearer(http.HandlerFunc(s.handleDeleteVoiceModel)))
	mux.Handle("POST /api/v1/voice/record/start", s.requireBearer(http.HandlerFunc(s.handleVoiceRecordStart)))
	mux.Handle("POST /api/v1/voice/record/stop", s.requireBearer(http.HandlerFunc(s.handleVoiceRecordStop)))
	mux.Handle("POST /api/v1/voice/transcribe", s.requireBearer(http.HandlerFunc(s.handleVoiceTranscribe)))
	mux.Handle("POST /api/v1/voice/synthesize", s.requireBearer(http.HandlerFunc(s.handleVoiceSynthesize)))
	mux.Handle("POST /api/v1/voice/test", s.requireBearer(http.HandlerFunc(s.handleVoiceTest)))
	mux.Handle("POST /api/v1/voice/stop", s.requireBearer(http.HandlerFunc(s.handleVoiceStop)))
	mux.Handle("POST /api/v1/voice/mute", s.requireBearer(http.HandlerFunc(s.handleVoiceMute)))
	mux.Handle("GET /api/v1/voice/utterances/{utteranceId}/audio", s.requireBearer(http.HandlerFunc(s.handleGetVoiceUtteranceAudio)))
	mux.Handle("POST /api/v1/voice/utterances/{utteranceId}/ack", s.requireBearer(http.HandlerFunc(s.handleAckVoiceUtterance)))
}

func (s *Server) handleGetVoiceStatus(w http.ResponseWriter, r *http.Request) {
	voiceSvc := s.service.Voice()
	if voiceSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "voice_unavailable", "voice service is not configured")
		return
	}
	writeJSON(w, http.StatusOK, voiceSvc.Status(r.Context()))
}

func (s *Server) handleUpdateVoiceConfig(w http.ResponseWriter, r *http.Request) {
	voiceSvc := s.service.Voice()
	if voiceSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "voice_unavailable", "voice service is not configured")
		return
	}
	var req appvoice.UpdateConfigRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "invalid voice settings payload")
		return
	}
	st, err := voiceSvc.UpdateConfig(r.Context(), req)
	if err != nil {
		writeVoiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleDownloadVoiceModel(w http.ResponseWriter, r *http.Request) {
	voiceSvc := s.service.Voice()
	if voiceSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "voice_unavailable", "voice service is not configured")
		return
	}
	var req struct {
		ModelID string `json:"model_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "invalid model download request")
		return
	}
	job, err := voiceSvc.StartModelDownload(req.ModelID)
	if err != nil {
		writeVoiceError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) handleMoveVoiceStorage(w http.ResponseWriter, r *http.Request) {
	voiceSvc := s.service.Voice()
	if voiceSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "voice_unavailable", "voice service is not configured")
		return
	}
	var req struct {
		ModelsDir string `json:"models_dir"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "invalid storage move request")
		return
	}
	st, err := voiceSvc.MoveStorage(r.Context(), req.ModelsDir)
	if err != nil {
		writeVoiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleDeleteVoiceModel(w http.ResponseWriter, r *http.Request) {
	voiceSvc := s.service.Voice()
	if voiceSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "voice_unavailable", "voice service is not configured")
		return
	}
	modelID := strings.TrimSpace(r.PathValue("modelId"))
	st, err := voiceSvc.DeleteModel(r.Context(), modelID)
	if err != nil {
		writeVoiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleVoiceRecordStart(w http.ResponseWriter, r *http.Request) {
	voiceSvc := s.service.Voice()
	if voiceSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "voice_unavailable", "voice service is not configured")
		return
	}
	if err := voiceSvc.StartLocalDictation(r.Context()); err != nil {
		writeVoiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recording": true})
}

func (s *Server) handleVoiceRecordStop(w http.ResponseWriter, r *http.Request) {
	voiceSvc := s.service.Voice()
	if voiceSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "voice_unavailable", "voice service is not configured")
		return
	}
	lang := strings.TrimSpace(r.URL.Query().Get("language"))
	res, err := voiceSvc.StopLocalDictation(r.Context(), lang)
	if err != nil {
		writeVoiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleVoiceTranscribe(w http.ResponseWriter, r *http.Request) {
	voiceSvc := s.service.Voice()
	if voiceSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "voice_unavailable", "voice service is not configured")
		return
	}
	lang := strings.TrimSpace(r.URL.Query().Get("language"))
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))

	var wavBytes []byte
	if strings.HasPrefix(ct, "application/json") {
		var req struct {
			AudioBase64 string `json:"audio_base64"`
			Language    string `json:"language"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, domainvoice.MaxAudioUploadBytes*4/3+4096)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", "invalid transcription JSON body")
			return
		}
		if req.Language != "" {
			lang = req.Language
		}
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(req.AudioBase64))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_audio", "invalid base64 audio payload")
			return
		}
		wavBytes = decoded
	} else {
		raw, err := io.ReadAll(io.LimitReader(r.Body, domainvoice.MaxAudioUploadBytes+1))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_audio", "failed to read audio body")
			return
		}
		wavBytes = raw
	}

	res, err := voiceSvc.Transcribe(r.Context(), wavBytes, lang)
	if err != nil {
		writeVoiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleVoiceSynthesize(w http.ResponseWriter, r *http.Request) {
	voiceSvc := s.service.Voice()
	if voiceSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "voice_unavailable", "voice service is not configured")
		return
	}
	var req struct {
		Text     string `json:"text"`
		Language string `json:"language"`
		Voice    string `json:"voice"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "invalid synthesize request")
		return
	}
	wavBytes, durMS, err := voiceSvc.Synthesize(r.Context(), req.Text, req.Language, req.Voice)
	if err != nil {
		writeVoiceError(w, err)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	if durMS > 0 {
		w.Header().Set("X-Conduit-Duration-MS", strconv.FormatInt(durMS, 10))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(wavBytes)
}

func (s *Server) handleVoiceTest(w http.ResponseWriter, r *http.Request) {
	voiceSvc := s.service.Voice()
	if voiceSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "voice_unavailable", "voice service is not configured")
		return
	}
	var req struct {
		Text     string `json:"text"`
		Language string `json:"language"`
		Voice    string `json:"voice"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req)
	text := strings.TrimSpace(req.Text)
	if text == "" {
		if strings.EqualFold(req.Language, "en") {
			text = "Hello from Conduit Experimental Voice Mode."
		} else {
			text = "Здравей от експерименталния гласов режим на Conduit."
		}
	}
	isRemote := strings.TrimSpace(r.Header.Get("X-Conduit-Remote-Session")) != ""
	res, err := voiceSvc.Speak(r.Context(), appvoice.SpeakRequest{
		BotID:            "system",
		Text:             text,
		Language:         req.Language,
		Voice:            req.Voice,
		RemoteClientHint: isRemote,
		LocalClientHint:  !isRemote,
	})
	if err != nil {
		writeVoiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleVoiceStop(w http.ResponseWriter, r *http.Request) {
	voiceSvc := s.service.Voice()
	if voiceSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "voice_unavailable", "voice service is not configured")
		return
	}
	cleared := voiceSvc.StopAll(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"stopped": true, "cleared": cleared})
}

func (s *Server) handleVoiceMute(w http.ResponseWriter, r *http.Request) {
	voiceSvc := s.service.Voice()
	if voiceSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "voice_unavailable", "voice service is not configured")
		return
	}
	var req struct {
		Muted bool `json:"muted"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "invalid mute request")
		return
	}
	st, err := voiceSvc.SetMuted(r.Context(), req.Muted)
	if err != nil {
		writeVoiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleGetVoiceUtteranceAudio(w http.ResponseWriter, r *http.Request) {
	voiceSvc := s.service.Voice()
	if voiceSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "voice_unavailable", "voice service is not configured")
		return
	}
	uttID := strings.TrimSpace(r.PathValue("utteranceId"))
	wavBytes, durMS, err := voiceSvc.UtteranceAudio(uttID)
	if err != nil {
		writeVoiceError(w, err)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "no-store")
	if durMS > 0 {
		w.Header().Set("X-Conduit-Duration-MS", strconv.FormatInt(durMS, 10))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(wavBytes)
}

func (s *Server) handleAckVoiceUtterance(w http.ResponseWriter, r *http.Request) {
	voiceSvc := s.service.Voice()
	if voiceSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "voice_unavailable", "voice service is not configured")
		return
	}
	uttID := strings.TrimSpace(r.PathValue("utteranceId"))
	voiceSvc.AckRemoteUtterance(uttID)
	writeJSON(w, http.StatusOK, map[string]any{"acknowledged": true})
}

func writeVoiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domainvoice.ErrVoiceDisabled):
		writeError(w, http.StatusConflict, "voice_disabled", err.Error())
	case errors.Is(err, domainvoice.ErrBotSpeakDenied):
		writeError(w, http.StatusForbidden, "bot_speak_denied", err.Error())
	case errors.Is(err, domainvoice.ErrInvalidConfig),
		errors.Is(err, domainvoice.ErrInvalidText),
		errors.Is(err, domainvoice.ErrInvalidAudio),
		errors.Is(err, domainvoice.ErrUnknownModel):
		writeError(w, http.StatusBadRequest, "invalid_voice_request", err.Error())
	case errors.Is(err, domainvoice.ErrRecordingInProgress),
		errors.Is(err, domainvoice.ErrNotRecording):
		writeError(w, http.StatusConflict, "voice_recording_state", err.Error())
	case errors.Is(err, domainvoice.ErrUtteranceNotFound):
		writeError(w, http.StatusNotFound, "utterance_not_found", err.Error())
	case errors.Is(err, domainvoice.ErrStorageUnavailable):
		writeError(w, http.StatusServiceUnavailable, "voice_storage_unavailable", err.Error())
	case errors.Is(err, domainvoice.ErrSidecarUnavailable),
		errors.Is(err, domainvoice.ErrModelNotInstalled):
		writeError(w, http.StatusServiceUnavailable, "voice_sidecar_unavailable", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "voice_error", err.Error())
	}
}
