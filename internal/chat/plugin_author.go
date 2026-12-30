package chat

import "strings"

// pluginAuthorPrefix marks the author of what a plugin wrote.
const pluginAuthorPrefix = "plugin:"

// PluginAuthor is the author id of the messages of a plugin.
func PluginAuthor(pluginID string) string { return pluginAuthorPrefix + pluginID }

// PluginOfAuthor returns the plugin that wrote a message, if one did.
func PluginOfAuthor(authorID string) (string, bool) {
	return strings.CutPrefix(authorID, pluginAuthorPrefix)
}
