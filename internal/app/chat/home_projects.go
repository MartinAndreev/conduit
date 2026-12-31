package chat

import (
	"context"
	"fmt"
	"strings"
	"unicode"
)

// maxHomeProjects bounds what the list adds to every message.
const maxHomeProjects = 40

// ProjectSummary is what a bot learns about a project in its own chat.
type ProjectSummary struct {
	Name string
	Path string
}

// ProjectListPort lists the projects of the user.
type ProjectListPort interface {
	ListProjects(ctx context.Context) ([]ProjectSummary, error)
}

// homeProjectsNote tells a bot in its own chat which projects there are. That
// chat belongs to no project, so otherwise the bot would search the whole disk
// for one that the user names.
func (s *Service) homeProjectsNote(ctx context.Context) string {
	if s.ProjectList == nil {
		return ""
	}
	projects, err := s.ProjectList.ListProjects(ctx)
	if err != nil || len(projects) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("This is your own chat with the user, outside any project. Your working folder here is empty on purpose. The user's projects in Conduit (name: folder):\n")
	for i, project := range projects {
		if i == maxHomeProjects {
			fmt.Fprintf(&b, "- and %d more\n", len(projects)-i)
			break
		}
		fmt.Fprintf(&b, "- %s: %s\n", oneLine(project.Name), oneLine(project.Path))
	}
	b.WriteString("When the user speaks about one of them, look in its folder instead of searching the disk. You can only read it from here. To change its files, or when reading is refused, tell the user to write to you in a thread of that project.")
	return b.String()
}

// oneLine keeps a name or a folder from starting a line of its own.
func oneLine(text string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, text))
}
