package chat

import (
	"context"

	domain "github.com/MartinAndreev/conduit/internal/chat"
)

// inheritedGroupDefaults returns the global addressing for a thread without
// stored settings. A thread that already has a group chat keeps all.
func (s *Service) inheritedGroupDefaults(ctx context.Context, projectID, threadID string) (domain.GroupChatDefaults, error) {
	if s.Defaults == nil {
		return domain.GroupChatDefaults{}, nil
	}
	defaults, err := s.Defaults.ChatDefaults()
	if err != nil {
		// Settings shows the error; a damaged settings file must not stop chats from opening.
		return domain.GroupChatDefaults{}, nil
	}
	if s.Store == nil {
		return defaults, nil
	}
	_, found, err := s.Store.FindConversation(ctx, domain.ConversationLookup{
		Mode:      domain.ModeGroup,
		ProjectID: projectID,
		ThreadID:  threadID,
	})
	if err != nil || found {
		return domain.GroupChatDefaults{}, err
	}
	return defaults, nil
}

// keepInheritedSettings stores what a new group chat inherits, so that it keeps
// it when the global setting changes. It runs before the chat is created, and
// stores nothing for all, which is what a chat without stored settings gets.
func (s *Service) keepInheritedSettings(ctx context.Context, projectID, threadID string) error {
	defaults, err := s.inheritedGroupDefaults(ctx, projectID, threadID)
	if err != nil || defaults.DefaultAddressing == "" || defaults.DefaultAddressing == domain.DefaultAddressAll {
		return err
	}
	return s.runtime().WithThreadSettingsLock(projectID, threadID, func() error {
		if _, found, err := s.Store.GetThreadSettings(ctx, projectID, threadID); err != nil || found {
			return err
		}
		settings, err := s.GetThreadSettings(ctx, projectID, threadID)
		if err != nil {
			return err
		}
		settings.Version = 1
		settings.UpdatedAt = s.now()
		_, err = s.Store.UpsertThreadSettings(ctx, settings)
		return err
	})
}
