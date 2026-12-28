package plugins

// ContributedServer is a language server of a plugin that is enabled and
// approved.
type ContributedServer struct {
	PluginID   string
	PluginName string
	// PluginDir holds the files that ContentHash identifies.
	PluginDir   string
	ContentHash string
	// LanguageName is for people. It is the id when the plugin has no name for it.
	LanguageName string
	Server       LanguageServerSpec
}
