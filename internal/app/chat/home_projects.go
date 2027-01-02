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

// homeChatNote tells a bot in its own chat where it is, what it may do there
// and which projects there are. That chat belongs to no project, so otherwise
// the bot would search the whole disk for one that the user names.
func (s *Service) homeChatNote(ctx context.Context, writable bool) string {
	var b strings.Builder
	b.WriteString("This is your own chat with the user, outside any project. ")
	if writable {
		b.WriteString("Your working folder belongs to you alone and stays between chats: create files and run commands there as the task needs. Do the work when the user asks for it, not only a plan. An action outside the folder asks the user with a card.\n")
	} else {
		b.WriteString("The user set you to read-only, so you cannot change files or run commands here.\n")
	}
	if s.ProjectList == nil {
		return b.String()
	}
	projects, err := s.ProjectList.ListProjects(ctx)
	if err != nil || len(projects) == 0 {
		return b.String()
	}
	b.WriteString("The user's projects in Conduit (name: folder):\n")
	for i, project := range projects {
		if i == maxHomeProjects {
			fmt.Fprintf(&b, "- and %d more\n", len(projects)-i)
			break
		}
		fmt.Fprintf(&b, "- %s: %s\n", oneLine(project.Name), oneLine(project.Path))
	}
	b.WriteString("When the user speaks about one of them, look in its folder instead of searching the disk. ")
	if writable {
		b.WriteString("Change something there only when the user asks for it. For more than a small change suggest a thread of that project, where you can get a branch of your own and the user sees the diff.")
	} else {
		b.WriteString("You can only read it. To change its files, the user can write to a bot in a thread of that project.")
	}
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
