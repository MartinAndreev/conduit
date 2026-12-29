package httpapi

import (
	"encoding/json"
	"net/http"

	botsrules "github.com/MartinAndreev/conduit/internal/bots/rules"
	domainchat "github.com/MartinAndreev/conduit/internal/chat"
	chatrules "github.com/MartinAndreev/conduit/internal/chat/rules"
)

const chatDefaultsUpdatedEvent = "chat.defaults.updated"

func (s *Server) handleGetChatDefaults(w http.ResponseWriter, _ *http.Request) {
	defaults, err := s.service.ProjectSettings().ChatDefaults()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "chat_defaults_read_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, defaults)
}

func (s *Server) handleUpdateChatDefaults(w http.ResponseWriter, r *http.Request) {
	store := s.service.ProjectSettings()
	if store == nil {
		writeError(w, http.StatusServiceUnavailable, "chat_defaults_unavailable", "settings store is unavailable")
		return
	}
	var req domainchat.GroupChatDefaults
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "invalid chat defaults payload")
		return
	}
	if !chatrules.ValidDefaultAddressingMode(req.DefaultAddressing) {
		writeError(w, http.StatusBadRequest, "invalid_request", "default_addressing must be all, explicit_only, or default_bot")
		return
	}
	if req.DefaultAddressing == domainchat.DefaultAddressBot {
		bid, ok := botsrules.NormalizeBotID(string(req.DefaultBotID))
		if !ok {
			writeError(w, http.StatusBadRequest, "invalid_request", "default_bot_id is required when default_addressing is default_bot")
			return
		}
		req.DefaultBotID = bid
	} else {
		req.DefaultBotID = ""
	}
	if err := store.SetChatDefaults(req); err != nil {
		writeError(w, http.StatusInternalServerError, "chat_defaults_save_failed", err.Error())
		return
	}
	if bus := s.service.Bus(); bus != nil {
		_, _ = bus.Publish(chatDefaultsUpdatedEvent, req)
	}
	writeJSON(w, http.StatusOK, req)
}
