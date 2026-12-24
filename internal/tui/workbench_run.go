package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"
)

// RunWorkbench launches the lightweight daemon-backed Conduit TUI and guarantees
// clean WebSocket teardown when the terminal session exits.
func RunWorkbench(ctx context.Context, backend WorkbenchBackend, options ...tea.ProgramOption) error {
	model := NewWorkbench(ctx, backend)
	defer model.Close()
	_, err := tea.NewProgram(model, options...).Run()
	return err
}
