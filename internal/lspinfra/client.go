// Package lspinfra implements a framed JSON-RPC 2.0 stdio LSP client with
// concurrent request/response multiplexing, publishDiagnostics caching, and
// bounded process-group shutdown (shutdown -> exit -> SIGTERM -> SIGKILL).
package lspinfra

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/lsp"
	"github.com/MartinAndreev/conduit/internal/lsp/rules"
)

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int64          `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Client manages one running stdio LSP server bound to a worktree root.
type Client struct {
	profile      lsp.Profile
	worktreeRoot string
	goModulePath string
	cmd          *exec.Cmd
	stdin        io.WriteCloser
	stdout       io.ReadCloser
	pid          int
	waitDone     chan struct{}

	writeMu sync.Mutex

	mu          sync.Mutex
	nextID      int64
	pending     map[int64]chan rpcMessage
	openedDocs  map[string]int
	diagnostics map[string][]lsp.Diagnostic
	diagWaiters map[string][]chan struct{}
	closed      bool

	// diskMu also keeps the messages about files in order.
	diskMu      sync.Mutex
	disk        map[string]fileStamp
	diskChecked time.Time
}

// StartClient launches an LSP server process and runs the LSP initialize/initialized handshake.
func StartClient(ctx context.Context, profile lsp.Profile, worktreeRoot string) (*Client, error) {
	exe := profile.ExecutablePath
	if exe == "" {
		exe = profile.Command
	}
	cmd := exec.Command(exe, profile.Args...)
	cmd.Dir = worktreeRoot
	scopeToPlugin(cmd, profile)
	configureLSPCmd(cmd)
	cmd.Stderr = io.Discard

	// Before the start, so that no change after it is missed.
	disk, diskChecked := listFiles(worktreeRoot, profile), time.Now()

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("lsp stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("lsp stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("start lsp server %s: %w", profile.ID, err)
	}

	c := &Client{
		profile:      profile,
		worktreeRoot: worktreeRoot,
		goModulePath: readGoModulePath(worktreeRoot),
		cmd:          cmd,
		stdin:        stdin,
		stdout:       stdout,
		pid:          cmd.Process.Pid,
		waitDone:     make(chan struct{}),
		pending:      make(map[int64]chan rpcMessage),
		openedDocs:   make(map[string]int),
		diagnostics:  make(map[string][]lsp.Diagnostic),
		diagWaiters:  make(map[string][]chan struct{}),
		disk:         disk,
		diskChecked:  diskChecked,
	}

	go c.readLoop()
	go func() {
		_ = cmd.Wait()
		close(c.waitDone)
		c.failAllPending()
	}()

	initCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	rootURI := (&url.URL{Scheme: "file", Path: filepath.ToSlash(worktreeRoot)}).String()
	initParams := map[string]any{
		"processId": os.Getpid(),
		"rootUri":   rootURI,
		"workspaceFolders": []map[string]any{
			{"uri": rootURI, "name": filepath.Base(worktreeRoot)},
		},
		"capabilities": map[string]any{
			"textDocument": map[string]any{
				"synchronization": map[string]any{
					"didSave": true,
				},
				"completion": map[string]any{
					"completionItem": map[string]any{
						"snippetSupport":      false,
						"documentationFormat": []string{"markdown", "plaintext"},
					},
				},
				"signatureHelp": map[string]any{
					"signatureInformation": map[string]any{
						"documentationFormat":    []string{"markdown", "plaintext"},
						"activeParameterSupport": true,
						"parameterInformation": map[string]any{
							"labelOffsetSupport": true,
						},
					},
				},
				"publishDiagnostics": map[string]any{},
				"definition":         map[string]any{},
				"references":         map[string]any{},
				"formatting":         map[string]any{},
				"rename": map[string]any{
					"prepareSupport": false,
				},
				"codeAction": map[string]any{
					"codeActionLiteralSupport": map[string]any{
						"codeActionKind": map[string]any{
							"valueSet": []string{
								"",
								"quickfix",
								"refactor",
								"refactor.extract",
								"refactor.inline",
								"refactor.rewrite",
								"source",
								"source.organizeImports",
							},
						},
					},
				},
				"documentSymbol": map[string]any{
					"hierarchicalDocumentSymbolSupport": true,
				},
				"hover": map[string]any{"contentFormat": []string{"markdown", "plaintext"}},
			},
		},
	}
	if len(profile.InitOptions) > 0 {
		initParams["initializationOptions"] = profile.InitOptions
	}
	if _, err := c.call(initCtx, "initialize", initParams); err != nil {
		_ = c.Close(context.Background())
		return nil, fmt.Errorf("lsp initialize (%s): %w", profile.ID, err)
	}
	if err := c.notify("initialized", map[string]any{}); err != nil {
		_ = c.Close(context.Background())
		return nil, fmt.Errorf("lsp initialized (%s): %w", profile.ID, err)
	}
	return c, nil
}

func (c *Client) PID() int             { return c.pid }
func (c *Client) Profile() lsp.Profile { return c.profile }

func (c *Client) failAllPending() {
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		c.closed = true
		for id, ch := range c.pending {
			close(ch)
			delete(c.pending, id)
		}
		for uri, waiters := range c.diagWaiters {
			for _, w := range waiters {
				close(w)
			}
			delete(c.diagWaiters, uri)
		}
		return nil
	})
}

func (c *Client) writeMessage(msg any) error {
	body, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body))
	return lockscope.WithMutexLock(&c.writeMu, func() error {
		if _, err := io.WriteString(c.stdin, header); err != nil {
			return err
		}
		_, err := c.stdin.Write(body)
		return err
	})
}

func (c *Client) notify(method string, params any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return c.writeMessage(rpcMessage{
		JSONRPC: "2.0",
		Method:  method,
		Params:  raw,
	})
}

func (c *Client) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	ch := make(chan rpcMessage, 1)
	var id int64
	var isClosed bool
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		if c.closed {
			isClosed = true
			return nil
		}
		c.nextID++
		id = c.nextID
		c.pending[id] = ch
		return nil
	})
	if isClosed {
		return nil, lsp.ErrClosed
	}

	if err := c.writeMessage(rpcMessage{
		JSONRPC: "2.0",
		ID:      &id,
		Method:  method,
		Params:  raw,
	}); err != nil {
		_ = lockscope.WithMutexLock(&c.mu, func() error {
			delete(c.pending, id)
			return nil
		})
		return nil, err
	}

	select {
	case resp, ok := <-ch:
		if !ok {
			return nil, lsp.ErrClosed
		}
		if resp.Error != nil {
			return nil, fmt.Errorf("lsp %s error (%d): %s", method, resp.Error.Code, resp.Error.Message)
		}
		return resp.Result, nil
	case <-ctx.Done():
		_ = lockscope.WithMutexLock(&c.mu, func() error {
			delete(c.pending, id)
			return nil
		})
		return nil, ctx.Err()
	}
}

func (c *Client) readLoop() {
	reader := bufio.NewReaderSize(c.stdout, 64*1024)
	for {
		contentLen := -1
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				break
			}
			if strings.HasPrefix(strings.ToLower(line), "content-length:") {
				val := strings.TrimSpace(line[len("content-length:"):])
				if n, perr := strconv.Atoi(val); perr == nil {
					contentLen = n
				}
			}
		}
		if contentLen <= 0 || contentLen > 16*1024*1024 {
			continue
		}
		payload := make([]byte, contentLen)
		if _, err := io.ReadFull(reader, payload); err != nil {
			return
		}
		var msg rpcMessage
		if json.Unmarshal(payload, &msg) != nil {
			continue
		}
		if msg.ID != nil && msg.Method == "" {
			// Response to our request.
			var ch chan rpcMessage
			_ = lockscope.WithMutexLock(&c.mu, func() error {
				ch = c.pending[*msg.ID]
				delete(c.pending, *msg.ID)
				return nil
			})
			if ch != nil {
				ch <- msg
			}
			continue
		}
		if msg.ID != nil && msg.Method != "" {
			// Server-to-client request (e.g. client/registerCapability, workspace/configuration).
			// Reply with empty null result so gopls/tsserver never stall.
			_ = c.writeMessage(rpcMessage{
				JSONRPC: "2.0",
				ID:      msg.ID,
				Result:  json.RawMessage("null"),
			})
			continue
		}
		if msg.Method == "textDocument/publishDiagnostics" {
			c.handlePublishDiagnostics(msg.Params)
		}
	}
}

func (c *Client) handlePublishDiagnostics(raw json.RawMessage) {
	var payload struct {
		URI         string `json:"uri"`
		Diagnostics []struct {
			Range    lsp.Range `json:"range"`
			Severity int       `json:"severity"`
			Code     any       `json:"code"`
			Source   string    `json:"source"`
			Message  string    `json:"message"`
		} `json:"diagnostics"`
	}
	if json.Unmarshal(raw, &payload) != nil || payload.URI == "" {
		return
	}
	items := make([]lsp.Diagnostic, 0, len(payload.Diagnostics))
	for _, d := range payload.Diagnostics {
		codeStr := ""
		if d.Code != nil {
			codeStr = fmt.Sprint(d.Code)
		}
		sev := d.Severity
		if sev == 0 {
			sev = 1
		}
		items = append(items, lsp.Diagnostic{
			Range:    d.Range,
			Severity: sev,
			Code:     codeStr,
			Source:   d.Source,
			Message:  d.Message,
		})
	}
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		c.diagnostics[payload.URI] = items
		for _, w := range c.diagWaiters[payload.URI] {
			close(w)
		}
		delete(c.diagWaiters, payload.URI)
		return nil
	})
}

// SyncDocument sends didOpen or didChange (and optional didSave) and waits up to
// waitBudget for fresh publishDiagnostics from the server.
func (c *Client) SyncDocument(ctx context.Context, uri, languageID, content string, saved bool, waitBudget time.Duration) ([]lsp.Diagnostic, error) {
	var (
		version    int
		firstOpen  bool
		diagSignal chan struct{}
	)
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		if cur, ok := c.openedDocs[uri]; ok {
			version = cur + 1
		} else {
			version = 1
			firstOpen = true
		}
		c.openedDocs[uri] = version
		diagSignal = make(chan struct{})
		c.diagWaiters[uri] = append(c.diagWaiters[uri], diagSignal)
		return nil
	})

	if firstOpen {
		if err := c.notify("textDocument/didOpen", map[string]any{
			"textDocument": map[string]any{
				"uri":        uri,
				"languageId": languageID,
				"version":    version,
				"text":       content,
			},
		}); err != nil {
			return nil, err
		}
	} else {
		if err := c.notify("textDocument/didChange", map[string]any{
			"textDocument": map[string]any{
				"uri":     uri,
				"version": version,
			},
			"contentChanges": []map[string]any{
				{"text": content},
			},
		}); err != nil {
			return nil, err
		}
	}
	if saved {
		_ = c.notify("textDocument/didSave", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"text":         content,
		})
	}

	if waitBudget > 0 {
		timer := time.NewTimer(waitBudget)
		select {
		case <-diagSignal:
			timer.Stop()
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
		}
	}

	var out []lsp.Diagnostic
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		out = append([]lsp.Diagnostic(nil), c.diagnostics[uri]...)
		return nil
	})
	return out, nil
}

// Complete queries textDocument/completion at (line, character).
func (c *Client) Complete(ctx context.Context, uri string, pos lsp.Position) ([]lsp.CompletionItem, error) {
	raw, err := c.call(ctx, "textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     pos,
	})
	if err != nil || len(raw) == 0 || string(raw) == "null" {
		return nil, err
	}
	type rawItem struct {
		Label         string `json:"label"`
		Kind          int    `json:"kind"`
		Detail        string `json:"detail"`
		InsertText    string `json:"insertText"`
		Documentation any    `json:"documentation"`
	}
	var list struct {
		Items []rawItem `json:"items"`
	}
	var items []rawItem
	if json.Unmarshal(raw, &list) == nil && len(list.Items) > 0 {
		items = list.Items
	} else {
		_ = json.Unmarshal(raw, &items)
	}
	if len(items) > 60 {
		items = items[:60]
	}
	out := make([]lsp.CompletionItem, 0, len(items))
	for _, it := range items {
		if strings.TrimSpace(it.Label) == "" {
			continue
		}
		doc := ""
		switch v := it.Documentation.(type) {
		case string:
			doc = v
		case map[string]any:
			if s, ok := v["value"].(string); ok {
				doc = s
			}
		}
		out = append(out, lsp.CompletionItem{
			Label:         it.Label,
			Kind:          it.Kind,
			Detail:        it.Detail,
			Documentation: doc,
			InsertText:    it.InsertText,
		})
	}
	return out, nil
}

// Definition queries textDocument/definition and maps URIs back to worktree-relative paths.
func (c *Client) Definition(ctx context.Context, uri string, pos lsp.Position) ([]lsp.Location, error) {
	raw, err := c.call(ctx, "textDocument/definition", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     pos,
	})
	if err != nil || len(raw) == 0 || string(raw) == "null" {
		return nil, err
	}
	type rawLoc struct {
		URI   string    `json:"uri"`
		Range lsp.Range `json:"range"`
	}
	type rawLink struct {
		TargetURI            string    `json:"targetUri"`
		TargetSelectionRange lsp.Range `json:"targetSelectionRange"`
		TargetRange          lsp.Range `json:"targetRange"`
	}
	var locs []rawLoc
	if json.Unmarshal(raw, &locs) != nil || len(locs) == 0 {
		var single rawLoc
		if json.Unmarshal(raw, &single) == nil && single.URI != "" {
			locs = []rawLoc{single}
		} else {
			var links []rawLink
			if json.Unmarshal(raw, &links) == nil {
				for _, lk := range links {
					r := lk.TargetSelectionRange
					if r == (lsp.Range{}) {
						r = lk.TargetRange
					}
					locs = append(locs, rawLoc{URI: lk.TargetURI, Range: r})
				}
			}
		}
	}
	out := make([]lsp.Location, 0, len(locs))
	for _, l := range locs {
		if l.URI == "" {
			continue
		}
		rel, external := rules.DecideRelPathFromURI(c.worktreeRoot, l.URI)
		out = append(out, lsp.Location{
			URI:      l.URI,
			Path:     rel,
			External: external,
			Range:    l.Range,
		})
	}
	return out, nil
}

// Hover queries textDocument/hover at (line, character). When the hovered
// symbol resolves inside the current worktree, it attaches Definition and
// removes dead pkg.go.dev links pointing at this workspace's own module.
func (c *Client) Hover(ctx context.Context, uri string, pos lsp.Position) (*lsp.HoverResult, error) {
	raw, err := c.call(ctx, "textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     pos,
	})
	if err != nil || len(raw) == 0 || string(raw) == "null" {
		return nil, err
	}
	var payload struct {
		Contents any        `json:"contents"`
		Range    *lsp.Range `json:"range"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return nil, nil
	}
	text := extractHoverText(payload.Contents)
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}

	var localDef *lsp.Location
	defCtx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	if locs, derr := c.Definition(defCtx, uri, pos); derr == nil && len(locs) > 0 {
		first := locs[0]
		if !first.External && first.Path != "" {
			localDef = &first
		}
	}
	cancel()

	if c.goModulePath != "" || localDef != nil {
		text = stripLocalPkgGoDevLinks(text, c.goModulePath, localDef != nil)
	}

	return &lsp.HoverResult{
		Contents:   text,
		Range:      payload.Range,
		Definition: localDef,
	}, nil
}

func readGoModulePath(worktreeRoot string) string {
	data, err := os.ReadFile(filepath.Join(worktreeRoot, "go.mod"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			mod := strings.TrimSpace(strings.TrimPrefix(line, "module "))
			mod = strings.Trim(mod, `"`)
			if idx := strings.Index(mod, "//"); idx >= 0 {
				mod = strings.TrimSpace(mod[:idx])
			}
			return mod
		}
	}
	return ""
}

// stripLocalPkgGoDevLinks removes gopls's generated `on pkg.go.dev` footer link
// when the link targets the workspace's own module or a worktree-local symbol.
func stripLocalPkgGoDevLinks(md, modulePath string, isLocalSymbol bool) string {
	lines := strings.Split(md, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.Contains(trimmed, "pkg.go.dev/") {
			matchesModule := modulePath != "" && strings.Contains(trimmed, "pkg.go.dev/"+modulePath)
			if matchesModule || isLocalSymbol {
				continue
			}
		}
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// SignatureHelp queries textDocument/signatureHelp for active call parameter docs.
func (c *Client) SignatureHelp(ctx context.Context, uri string, pos lsp.Position) (*lsp.SignatureHelpResult, error) {
	raw, err := c.call(ctx, "textDocument/signatureHelp", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     pos,
	})
	if err != nil || len(raw) == 0 || string(raw) == "null" {
		return nil, err
	}
	var payload struct {
		Signatures []struct {
			Label           string `json:"label"`
			Documentation   any    `json:"documentation"`
			ActiveParameter *int   `json:"activeParameter"`
			Parameters      []struct {
				Label         any `json:"label"`
				Documentation any `json:"documentation"`
			} `json:"parameters"`
		} `json:"signatures"`
		ActiveSignature int `json:"activeSignature"`
		ActiveParameter int `json:"activeParameter"`
	}
	if json.Unmarshal(raw, &payload) != nil || len(payload.Signatures) == 0 {
		return nil, nil
	}
	idx := payload.ActiveSignature
	if idx < 0 || idx >= len(payload.Signatures) {
		idx = 0
	}
	sig := payload.Signatures[idx]
	activeParam := payload.ActiveParameter
	if sig.ActiveParameter != nil {
		activeParam = *sig.ActiveParameter
	}
	params := make([]lsp.SignatureParameter, 0, len(sig.Parameters))
	for _, p := range sig.Parameters {
		lbl := ""
		switch v := p.Label.(type) {
		case string:
			lbl = v
		case []any:
			if len(v) == 2 {
				if start, ok1 := v[0].(float64); ok1 {
					if end, ok2 := v[1].(float64); ok2 {
						s, e := int(start), int(end)
						if s >= 0 && e <= len(sig.Label) && s < e {
							lbl = sig.Label[s:e]
						}
					}
				}
			}
		}
		params = append(params, lsp.SignatureParameter{
			Label:         lbl,
			Documentation: extractHoverText(p.Documentation),
		})
	}
	return &lsp.SignatureHelpResult{
		Label:           sig.Label,
		Documentation:   extractHoverText(sig.Documentation),
		Parameters:      params,
		ActiveParameter: activeParam,
	}, nil
}

func extractHoverText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case map[string]any:
		if s, ok := t["value"].(string); ok {
			return s
		}
	case []any:
		var parts []string
		for _, item := range t {
			if s := extractHoverText(item); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n\n")
	}
	return ""
}

// Format queries textDocument/formatting and returns raw TextEdits.
func (c *Client) Format(ctx context.Context, uri string, opts lsp.FormatOptions) ([]lsp.TextEdit, error) {
	tabSize := opts.TabSize
	if tabSize <= 0 {
		tabSize = 4
	}
	raw, err := c.call(ctx, "textDocument/formatting", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"options": map[string]any{
			"tabSize":      tabSize,
			"insertSpaces": opts.InsertSpaces,
		},
	})
	if err != nil || len(raw) == 0 || string(raw) == "null" {
		return nil, err
	}
	var rawEdits []struct {
		Range   lsp.Range `json:"range"`
		NewText string    `json:"newText"`
	}
	if err := json.Unmarshal(raw, &rawEdits); err != nil {
		return nil, nil
	}
	out := make([]lsp.TextEdit, 0, len(rawEdits))
	for _, e := range rawEdits {
		out = append(out, lsp.TextEdit{Range: e.Range, NewText: e.NewText})
	}
	return out, nil
}

// References queries textDocument/references and maps URIs to worktree-relative paths.
func (c *Client) References(ctx context.Context, uri string, pos lsp.Position, includeDecl bool) ([]lsp.Location, error) {
	raw, err := c.call(ctx, "textDocument/references", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     pos,
		"context": map[string]any{
			"includeDeclaration": includeDecl,
		},
	})
	if err != nil || len(raw) == 0 || string(raw) == "null" {
		return nil, err
	}
	var rawLocs []struct {
		URI   string    `json:"uri"`
		Range lsp.Range `json:"range"`
	}
	if err := json.Unmarshal(raw, &rawLocs); err != nil {
		return nil, nil
	}
	out := make([]lsp.Location, 0, len(rawLocs))
	for _, l := range rawLocs {
		if l.URI == "" {
			continue
		}
		rel, external := rules.DecideRelPathFromURI(c.worktreeRoot, l.URI)
		out = append(out, lsp.Location{
			URI:      l.URI,
			Path:     rel,
			External: external,
			Range:    l.Range,
		})
	}
	return out, nil
}

// Rename queries textDocument/rename and normalizes the returned WorkspaceEdit.
func (c *Client) Rename(ctx context.Context, uri string, pos lsp.Position, newName string) (*lsp.WorkspaceEdit, error) {
	raw, err := c.call(ctx, "textDocument/rename", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     pos,
		"newName":      newName,
	})
	if err != nil || len(raw) == 0 || string(raw) == "null" {
		return nil, err
	}
	return c.parseWorkspaceEdit(raw), nil
}

// CodeActions queries textDocument/codeAction for a range and optional diagnostics.
func (c *Client) CodeActions(ctx context.Context, uri string, rng lsp.Range, diags []lsp.Diagnostic) ([]lsp.CodeAction, error) {
	lspDiags := make([]map[string]any, 0, len(diags))
	for _, d := range diags {
		m := map[string]any{
			"range":    d.Range,
			"severity": d.Severity,
			"message":  d.Message,
		}
		if d.Source != "" {
			m["source"] = d.Source
		}
		if d.Code != "" {
			m["code"] = d.Code
		}
		lspDiags = append(lspDiags, m)
	}
	raw, err := c.call(ctx, "textDocument/codeAction", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"range":        rng,
		"context": map[string]any{
			"diagnostics": lspDiags,
		},
	})
	if err != nil || len(raw) == 0 || string(raw) == "null" {
		return nil, err
	}
	var rawActions []struct {
		Title       string          `json:"title"`
		Kind        string          `json:"kind"`
		IsPreferred bool            `json:"isPreferred"`
		Edit        json.RawMessage `json:"edit"`
	}
	if err := json.Unmarshal(raw, &rawActions); err != nil {
		return nil, nil
	}
	out := make([]lsp.CodeAction, 0, len(rawActions))
	for _, a := range rawActions {
		if strings.TrimSpace(a.Title) == "" {
			continue
		}
		var wsEdit *lsp.WorkspaceEdit
		if len(a.Edit) > 0 && string(a.Edit) != "null" {
			wsEdit = c.parseWorkspaceEdit(a.Edit)
		}
		// Only surface actions that carry concrete edits we can apply directly.
		if wsEdit == nil || len(wsEdit.Files) == 0 {
			continue
		}
		out = append(out, lsp.CodeAction{
			Title:       a.Title,
			Kind:        a.Kind,
			IsPreferred: a.IsPreferred,
			Edit:        wsEdit,
		})
	}
	return out, nil
}

// DocumentSymbols queries textDocument/documentSymbol (supporting both
// hierarchical DocumentSymbol[] and flat SymbolInformation[]).
func (c *Client) DocumentSymbols(ctx context.Context, uri string) ([]lsp.DocumentSymbol, error) {
	raw, err := c.call(ctx, "textDocument/documentSymbol", map[string]any{
		"textDocument": map[string]any{"uri": uri},
	})
	if err != nil || len(raw) == 0 || string(raw) == "null" {
		return nil, err
	}
	type rawDocSymbol struct {
		Name           string         `json:"name"`
		Detail         string         `json:"detail"`
		Kind           int            `json:"kind"`
		Range          lsp.Range      `json:"range"`
		SelectionRange lsp.Range      `json:"selectionRange"`
		Children       []rawDocSymbol `json:"children"`
		ContainerName  string         `json:"containerName"`
		Location       *struct {
			Range lsp.Range `json:"range"`
		} `json:"location"`
	}
	var rawSyms []rawDocSymbol
	if err := json.Unmarshal(raw, &rawSyms); err != nil {
		return nil, nil
	}
	var convert func(list []rawDocSymbol) []lsp.DocumentSymbol
	convert = func(list []rawDocSymbol) []lsp.DocumentSymbol {
		out := make([]lsp.DocumentSymbol, 0, len(list))
		for _, s := range list {
			if strings.TrimSpace(s.Name) == "" {
				continue
			}
			rng := s.Range
			sel := s.SelectionRange
			if s.Location != nil && rng == (lsp.Range{}) {
				rng = s.Location.Range
				sel = s.Location.Range
			}
			if sel == (lsp.Range{}) {
				sel = rng
			}
			out = append(out, lsp.DocumentSymbol{
				Name:           s.Name,
				Detail:         s.Detail,
				Kind:           s.Kind,
				Range:          rng,
				SelectionRange: sel,
				ContainerName:  s.ContainerName,
				Children:       convert(s.Children),
			})
		}
		return out
	}
	return convert(rawSyms), nil
}

func (c *Client) parseWorkspaceEdit(raw json.RawMessage) *lsp.WorkspaceEdit {
	type rawEdit struct {
		Range   lsp.Range `json:"range"`
		NewText string    `json:"newText"`
	}
	var payload struct {
		Changes         map[string][]rawEdit `json:"changes"`
		DocumentChanges []struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
			Edits []rawEdit `json:"edits"`
		} `json:"documentChanges"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	byURI := make(map[string][]lsp.TextEdit)
	order := make([]string, 0)
	addEdit := func(u string, edits []rawEdit) {
		if u == "" || len(edits) == 0 {
			return
		}
		if _, exists := byURI[u]; !exists {
			order = append(order, u)
		}
		for _, e := range edits {
			byURI[u] = append(byURI[u], lsp.TextEdit{Range: e.Range, NewText: e.NewText})
		}
	}
	for u, edits := range payload.Changes {
		addEdit(u, edits)
	}
	for _, dc := range payload.DocumentChanges {
		addEdit(dc.TextDocument.URI, dc.Edits)
	}
	if len(order) == 0 {
		return nil
	}
	files := make([]lsp.FileTextEdits, 0, len(order))
	for _, u := range order {
		rel, external := rules.DecideRelPathFromURI(c.worktreeRoot, u)
		if external || rel == "" {
			continue
		}
		files = append(files, lsp.FileTextEdits{
			URI:   u,
			Path:  rel,
			Edits: byURI[u],
		})
	}
	return &lsp.WorkspaceEdit{Files: files}
}

// Close gracefully sends LSP shutdown + exit, then terminates the server's
// process group with bounded SIGTERM -> SIGKILL escalation so no LSP leaks.
func (c *Client) Close(ctx context.Context) error {
	shutCtx, cancel := context.WithTimeout(ctx, 700*time.Millisecond)
	_, _ = c.call(shutCtx, "shutdown", nil)
	cancel()
	_ = c.notify("exit", nil)
	_ = c.stdin.Close()
	_ = c.stdout.Close()
	c.failAllPending()

	select {
	case <-c.waitDone:
		return nil
	case <-time.After(400 * time.Millisecond):
	case <-ctx.Done():
	}

	terminateLSPProcess(c.cmd, c.pid, false)
	select {
	case <-c.waitDone:
		return nil
	case <-time.After(500 * time.Millisecond):
	case <-ctx.Done():
	}

	terminateLSPProcess(c.cmd, c.pid, true)
	select {
	case <-c.waitDone:
		return nil
	case <-time.After(1500 * time.Millisecond):
		return errors.New("timed out waiting for lsp process exit")
	case <-ctx.Done():
		return ctx.Err()
	}
}
