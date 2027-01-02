package claude

import (
	"context"
	"encoding/json"
	"regexp"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
)

// mcpStatusTimeout bounds asking claude about its MCP servers. Without an answer
// the tool counts as one that changes something.
const mcpStatusTimeout = 5 * time.Second

// readingTools keeps what claude last said about its MCP tools, by the names
// that claude calls them with. A tool that is missing has to be asked about,
// because servers connect, and change their tools, during the session.
type readingTools struct {
	mu    sync.Mutex
	known map[string]bool
}

func (r *readingTools) get(tool string) (reads, known bool) {
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		reads, known = r.known[tool]
		return nil
	})
	return reads, known
}

func (r *readingTools) set(known map[string]bool) {
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		r.known = known
		return nil
	})
}

// whetherToolReads calls then once. It runs on the reader goroutine, and so
// does then when claude answers, in order with claude's other messages.
func (s *session) whetherToolReads(tool string, then func(reads bool)) {
	if reads, known := s.readingTools.get(tool); known {
		then(reads)
		return
	}
	var once sync.Once
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), mcpStatusTimeout)
		defer cancel()
		_, _, _ = s.transport.controlCommitting(ctx, struct {
			Subtype string `json:"subtype"`
		}{Subtype: "mcp_status"}, func(reply controlReply) {
			once.Do(func() {
				if reply.err == nil {
					s.readingTools.set(readingToolsIn(reply.response))
				}
				reads, _ := s.readingTools.get(tool)
				then(reads)
			})
		})
		once.Do(func() { then(false) }) // claude did not answer.
	}()
}

var notInToolNames = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// readingToolsIn reads the reply to mcp_status. Two servers can get the same
// name here; then the tool reads only if both say so.
func readingToolsIn(response json.RawMessage) map[string]bool {
	var status struct {
		Servers []struct {
			Name  string `json:"name"`
			Tools []struct {
				Name        string `json:"name"`
				Annotations struct {
					ReadOnly    bool `json:"readOnly"`
					Destructive bool `json:"destructive"`
				} `json:"annotations"`
			} `json:"tools"`
		} `json:"mcpServers"`
	}
	known := map[string]bool{}
	if json.Unmarshal(response, &status) != nil {
		return known
	}
	for _, server := range status.Servers {
		for _, tool := range server.Tools {
			name := "mcp__" + notInToolNames.ReplaceAllString(server.Name, "_") + "__" + notInToolNames.ReplaceAllString(tool.Name, "_")
			reads := tool.Annotations.ReadOnly && !tool.Annotations.Destructive
			if before, taken := known[name]; taken {
				reads = reads && before
			}
			known[name] = reads
		}
	}
	return known
}
