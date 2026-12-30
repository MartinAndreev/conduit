package main

import (
	domainautomations "github.com/MartinAndreev/conduit/internal/automations"
	domainkanban "github.com/MartinAndreev/conduit/internal/kanban"
)

// boardColumnChanged is the event of a moved card for automations. A card that
// a plugin moves gives none: an automation starts agents, which a plugin may do
// only with its own permission, limit and stop.
func boardColumnChanged(payload any) (domainautomations.Event, bool) {
	moved, _ := payload.(map[string]any)
	card, hasCard := moved["card"].(domainkanban.Card)
	from, _ := moved["from_status"].(domainkanban.Status)
	to, _ := moved["target_status"].(domainkanban.Status)
	byPlugin, _ := moved["by_plugin"].(string)
	if !hasCard || from == to || byPlugin != "" {
		return domainautomations.Event{}, false
	}
	return domainautomations.Event{
		TriggerKind:   domainautomations.TriggerBoardColumnChanged,
		ProjectID:     card.ProjectID,
		ThreadID:      card.LinkedThreadID,
		CardID:        card.ID,
		CardTitle:     card.Title,
		FromColumn:    string(from),
		ToColumn:      string(to),
		AssignedBotID: card.Assignee,
		Success:       true,
	}, true
}
