package chat

import (
	"context"

	domain "github.com/MartinAndreev/conduit/internal/chat"
)

// PostPluginMessage writes a message of a plugin. No bot starts because of it.
func (s *Service) PostPluginMessage(ctx context.Context, conversationID, pluginID, text string) (domain.Message, error) {
	return s.appendUnattendedMessage(ctx, conversationID, domain.PluginAuthor(pluginID), text)
}
