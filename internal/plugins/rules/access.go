package rules

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

var plainArgRe = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./\\~-]+$`)

// CommandLine writes a command so that different commands never look the same.
func CommandLine(command string, args []string) string {
	words := make([]string, 0, len(args)+1)
	for _, word := range append([]string{command}, args...) {
		if !plainArgRe.MatchString(word) {
			word = strconv.Quote(word)
		}
		words = append(words, word)
	}
	return strings.Join(words, " ")
}

// DescribeAccess lists what a manifest asks for.
func DescribeAccess(m plugins.Manifest) plugins.AccessSummary {
	out := plugins.AccessSummary{
		Level:       m.Execution,
		Permissions: m.Permissions,
		Events:      m.Events,
		Panels:      m.Contributes.Panels,
		Renderers:   m.Contributes.Renderers,
		Languages:   m.Contributes.Languages,
	}
	if b := m.Backend; b != nil {
		if b.Transport != plugins.TransportBuiltin {
			out.Processes = append(out.Processes, plugins.ProcessAccess{
				Source: plugins.ProcessBackend, Command: b.Command, Args: b.Args,
				CommandLine: CommandLine(b.Command, b.Args), DownloadsCode: DecideProgram(b.Command, b.Args).Kind == ProgramDownloadsCode,
			})
		}
		if b.CredentialProvider != "" {
			out.Credentials = append(out.Credentials, plugins.CredentialAccess{Provider: b.CredentialProvider, EnvVar: b.CredentialVariable()})
		}
		out.Environment = b.EnvPassthrough
		out.Methods = b.Methods
		out.Connections = b.Connections
		out.ToolsFromServer = b.Transport == plugins.TransportMCPStdio
	}
	for _, server := range m.Contributes.LanguageServers {
		out.Processes = append(out.Processes, plugins.ProcessAccess{
			Source: plugins.ProcessLanguageServer, Command: server.Command, Args: server.Args,
			CommandLine: CommandLine(server.Command, server.Args), LanguageID: server.LanguageID,
			DownloadsCode: DecideProgram(server.Command, server.Args).Kind == ProgramDownloadsCode,
		})
	}
	for _, tool := range m.Contributes.Tools {
		out.Tools = append(out.Tools, plugins.ToolAccess{Name: tool.Name, Description: tool.Description, Access: tool.Access, Method: tool.Method})
	}
	return out
}

// writeToolMethod stands between the tool and its method in Grants.WriteTools.
// The name of a tool has no spaces.
const writeToolMethod = " ("

func writeToolName(granted string) string {
	name, _, _ := strings.Cut(granted, writeToolMethod)
	return name
}

// ReadsOf lists what a plugin declares as only reading.
func ReadsOf(access plugins.AccessSummary) plugins.Reads {
	out := plugins.Reads{ServerDecides: access.ToolsFromServer}
	for _, tool := range access.Tools {
		if tool.Access != plugins.AccessWrite {
			out.Tools = append(out.Tools, tool.Name)
		}
	}
	for _, method := range access.Methods {
		if method.Access != plugins.AccessWrite {
			out.Methods = append(out.Methods, method.Name)
		}
	}
	return out
}

// GrantsOf reduces an access summary to the rights that an approval stores.
func GrantsOf(access plugins.AccessSummary) plugins.Grants {
	var out plugins.Grants
	for _, permission := range access.Permissions {
		out.Permissions = append(out.Permissions, string(permission))
	}
	for _, event := range access.Events {
		out.Events = append(out.Events, string(event))
	}
	for _, process := range access.Processes {
		out.Processes = append(out.Processes, process.CommandLine)
	}
	for _, credential := range access.Credentials {
		out.Credentials = append(out.Credentials, credential.Provider)
	}
	out.Environment = slices.Clone(access.Environment)
	for _, tool := range access.Tools {
		if tool.Access == plugins.AccessWrite {
			out.WriteTools = append(out.WriteTools, tool.Name+writeToolMethod+tool.Method+")")
		}
	}
	for _, method := range access.Methods {
		if method.Access == plugins.AccessWrite {
			out.WriteMethods = append(out.WriteMethods, method.Name)
		}
	}
	if access.Connections != nil {
		for _, field := range access.Connections.Fields {
			if field.Type == plugins.FieldSecret {
				out.ConnectionSecrets = append(out.ConnectionSecrets, field.Label+" ("+field.ID+")")
			}
		}
		out.WriteConnections = access.Connections.AllowWriteToggle
	}
	for _, list := range []*[]string{&out.ConnectionSecrets, &out.Permissions, &out.Events, &out.Processes, &out.Credentials, &out.Environment, &out.WriteTools, &out.WriteMethods} {
		slices.Sort(*list)
		*list = slices.Compact(*list)
	}
	return out
}
