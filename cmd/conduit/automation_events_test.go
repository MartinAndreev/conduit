package main

import (
	"context"
	"path/filepath"
	"testing"

	appkanban "github.com/MartinAndreev/conduit/internal/app/kanban"
	domainkanban "github.com/MartinAndreev/conduit/internal/kanban"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

func TestOnlyPeopleStartAutomationsByMovingACard(t *testing.T) {
	ctx := context.Background()
	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	var moved any
	cards := appkanban.NewService(appkanban.Config{Store: store.Kanban(), PublishLive: func(kind string, payload any) {
		if kind == appkanban.EventCardMoved {
			moved = payload
		}
	}})
	card, err := cards.CreateCard(ctx, appkanban.CreateCardRequest{ProjectID: "p1", Title: "Checkout", Status: domainkanban.StatusBacklog})
	if err != nil {
		t.Fatal(err)
	}
	move := func(to domainkanban.Status, plugin string) bool {
		t.Helper()
		if _, err := cards.MoveCard(ctx, appkanban.MoveCardRequest{ProjectID: "p1", CardID: card.ID, TargetStatus: to, ByPlugin: plugin}); err != nil {
			t.Fatal(err)
		}
		event, ok := boardColumnChanged(moved)
		if ok && (event.CardID != card.ID || event.ToColumn != string(to) || event.CardTitle != "Checkout") {
			t.Fatalf("event = %+v", event)
		}
		return ok
	}
	if move(domainkanban.StatusInProgress, "acme.helper") {
		t.Error("a plugin started an automation")
	}
	if !move(domainkanban.StatusBacklog, "") {
		t.Error("a person did not start it")
	}
	if move(domainkanban.StatusBacklog, "") {
		t.Error("a move inside the column started it")
	}
}
