package plugins

// PanelCommand is something that a panel asks Conduit to do.
type PanelCommand string

const (
	CommandFilesRead      PanelCommand = "files.read"
	CommandBackendCall    PanelCommand = "backend.call"
	CommandBackendCancel  PanelCommand = "backend.cancel"
	CommandStorageGet     PanelCommand = "storage.get"
	CommandStorageSet     PanelCommand = "storage.set"
	CommandClipboardWrite PanelCommand = "clipboard.write"
	CommandChatCompose    PanelCommand = "chat.compose"
)

// PanelView is the panel or the renderer that a session shows.
type PanelView struct {
	ID         string
	Title      string
	Kind       PanelKind
	Entry      string
	Renderer   bool
	Extensions []string
}

// FindView returns a panel or a renderer of the manifest. Exactly one of the
// two ids must be set.
func (m Manifest) FindView(panelID, rendererID string) (PanelView, bool) {
	if (panelID == "") == (rendererID == "") {
		return PanelView{}, false
	}
	for _, panel := range m.Contributes.Panels {
		if panel.ID == panelID {
			return PanelView{ID: panel.ID, Title: panel.Title, Kind: panel.Kind, Entry: panel.Entry}, true
		}
	}
	for _, renderer := range m.Contributes.Renderers {
		if renderer.ID == rendererID {
			return PanelView{
				ID: renderer.ID, Title: renderer.Title, Kind: PanelHTML, Entry: renderer.Entry,
				Renderer: true, Extensions: renderer.Extensions,
			}, true
		}
	}
	return PanelView{}, false
}
