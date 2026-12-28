package tui

import (
	"context"
	"errors"
	"testing"

	"charm.land/bubbles/v2/spinner"
)

func TestWorkbenchSpinnerStopsWhenHidden(t *testing.T) {
	m := NewWorkbench(context.Background(), nil)
	defer m.Close()
	if m.startSpinner() == nil || m.startSpinner() != nil {
		t.Fatal("only one tick loop may run")
	}
	if _, cmd := m.Update(spinner.TickMsg{}); cmd == nil {
		t.Fatal("ticks must continue while connecting")
	}
	m.wsState = wsStateConnected
	if _, cmd := m.Update(spinner.TickMsg{}); cmd != nil || m.spinning {
		t.Fatal("ticks must stop when connected and idle")
	}
	if _, cmd := m.Update(wsErrorMsg{err: errors.New("lost")}); cmd == nil || !m.spinning {
		t.Fatal("ticks must resume while reconnecting")
	}
}
