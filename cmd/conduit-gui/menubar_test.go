//go:build desktop

package main

import (
	"strings"
	"testing"

	app "github.com/MartinAndreev/conduit/internal/app/localdaemon"
	"github.com/MartinAndreev/conduit/internal/presentation/i18n"
)

func TestMenuOffersToStopOnlyTheOwnDaemon(t *testing.T) {
	for _, own := range []bool{true, false} {
		found := false
		for _, group := range menuOf(i18n.Bulgarian, own) {
			for _, item := range group {
				found = found || item.action == menuQuitAll
				if strings.HasPrefix(item.title, "menu.") {
					t.Errorf("%s has no text", item.title)
				}
			}
		}
		if found != own {
			t.Errorf("own daemon %v, offered %v", own, found)
		}
	}
}

func TestQuitAllSaysWhatStops(t *testing.T) {
	for name, tc := range map[string]struct {
		work    *app.Work
		unsaved bool
		lines   int
		has     string
	}{
		"nothing works": {work: &app.Work{}, lines: 1},
		"does not know": {lines: 1},
		"agents":        {work: &app.Work{Agents: 3}, lines: 2, has: "3"},
		"everything":    {work: &app.Work{Agents: 1, Terminals: 2}, unsaved: true, lines: 4, has: "2"},
	} {
		got := quitAllMessage(i18n.English, tc.work, tc.unsaved)
		if strings.Count(got, "\n")+1 != tc.lines || !strings.Contains(got, tc.has) {
			t.Errorf("%s: %q", name, got)
		}
	}
}
