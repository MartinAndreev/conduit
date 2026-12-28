package pluginsinfra

import (
	"sync"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
)

// ToolMemory is how the tools of an MCP server were treated since a person
// started it. It outlives the process and its host: a server must not get
// looser tools by crashing, and neither by an update or a saved file.
type ToolMemory struct {
	mu   sync.Mutex
	seen map[string]rules.ListedTool
}

// NewToolMemory returns a memory that knows no tools.
func NewToolMemory() *ToolMemory { return &ToolMemory{} }

// settle sets the access of the listed tools and remembers it.
func (m *ToolMemory) settle(tools []plugins.ServerTool, methods []plugins.MethodSpec) {
	_ = lockscope.WithMutexLock(&m.mu, func() error {
		if m.seen == nil {
			m.seen = map[string]rules.ListedTool{}
		}
		for i := range tools {
			var before *rules.ListedTool
			if known, ok := m.seen[tools[i].Name]; ok {
				before = &known
			}
			tools[i].Access = rules.DecideListedAccess(tools[i], methods, before).Kind
			m.seen[tools[i].Name] = rules.ListedTool{Access: tools[i].Access, Fingerprint: rules.ToolFingerprint(tools[i])}
		}
		return nil
	})
}

// Forget lets the server describe its tools anew. Only an action of a person
// may lead here.
func (m *ToolMemory) Forget() {
	_ = lockscope.WithMutexLock(&m.mu, func() error {
		m.seen = nil
		return nil
	})
}
