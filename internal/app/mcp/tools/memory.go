package tools

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/memory"
	"github.com/MartinAndreev/conduit/internal/memory/compose"
	"github.com/MartinAndreev/conduit/internal/memory/records"
)

func memoryTools() []ToolEntry {
	return []ToolEntry{
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolSearchMemory,
				Description:        "Search approved project memory records in the current project.",
				RequiredCapability: mcp.CapMemoryRead,
				Scope:              mcp.ToolScopeProject,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"query":{"type":"string","description":"Search query terms"},
						"limit":{"type":"integer","minimum":1,"maximum":25},
						"project_id":{"type":"string"}
					},
					"required":["query"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.MemoryReader != nil },
			Execute:       handleSearchMemory,
		},
		{
			Spec: mcp.ToolSpec{
				Name: mcp.ToolProposeMemory,
				Description: "Propose a durable shared Project Memory record (queued as agent_claim for human approval in the Memory Inspector). " +
					"Use whenever you discover an architectural decision, codebase convention, hard constraint, verified domain fact, or non-obvious gotcha/pitfall that future turns or teammates should know. " +
					"Categories: decision, convention, constraint, fact, gotcha. File source hashes are computed automatically when omitted.",
				RequiredCapability: mcp.CapMemoryPropose,
				Scope:              mcp.ToolScopeProject,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"category":{"type":"string","enum":["decision","convention","constraint","fact","gotcha"]},
						"content":{"type":"string","description":"Concise, durable factual statement (no transient PR/task status or secrets)"},
						"sources":{"type":"array","items":{"type":"object","properties":{"kind":{"type":"string","enum":["file","spec","event","assignment"]},"path":{"type":"string"},"ref":{"type":"string"},"hash":{"type":"string"}}}},
						"project_id":{"type":"string"}
					},
					"required":["category","content"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.MemoryProposer != nil },
			Execute:       handleProposeMemory,
		},
	}
}

func handleSearchMemory(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.MemoryReader == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		Query     string `json:"query"`
		Limit     int    `json:"limit"`
		ProjectID string `json:"project_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.Query) == "" {
		return nil, &ToolError{Code: "invalid_arguments", Message: "query must not be empty"}
	}
	limit := clampLimit(args.Limit, defaultSearchLimit, maxSearchLimit)

	res, err := ports.MemoryReader.SearchRecords(ctx, compose.SearchQuery{
		ProjectID: lease.ProjectID,
		Text:      args.Query,
		ScanLimit: defaultSearchScanLimit,
	})
	if err != nil {
		return nil, err
	}

	red := ports.redactor()
	type itemDTO struct {
		RecordID     string                  `json:"record_id"`
		VersionID    string                  `json:"version_id"`
		Category     memory.RecordCategory   `json:"category"`
		Status       memory.RecordStatus     `json:"status"`
		Content      string                  `json:"content"`
		Labels       []memory.RetrievalLabel `json:"labels,omitempty"`
		MatchedTerms int                     `json:"matched_terms"`
	}

	items := make([]itemDTO, 0, limit)
	truncated := false
	for _, hit := range res.Hits {
		if hit.ContentDeleted {
			continue
		}
		applicability := evaluateApplicability(ctx, ports, lease.ProjectID, hit.Sources)
		dec := memory.DecideRetrievalEligibility(memory.RetrievalFacts{
			TargetProjectID:      lease.ProjectID,
			CurrentAttemptID:     lease.AttemptID,
			RecordFound:          hit.RecordFound,
			Record:               hit.Record,
			Version:              hit.Version,
			ExactVersionApproved: hit.ExactVersionApproved,
			FromIndex:            true,
			Applicability:        applicability,
		})
		if dec.Kind != memory.RetrievalEligible {
			continue
		}
		if len(items) >= limit {
			truncated = true
			break
		}
		items = append(items, itemDTO{
			RecordID:     hit.Record.ID,
			VersionID:    hit.Version.ID,
			Category:     hit.Record.Category,
			Status:       hit.Record.Status,
			Content:      red.Redact(hit.Version.Content).Text,
			Labels:       dec.Labels,
			MatchedTerms: hit.MatchedTerms,
		})
	}

	return map[string]any{
		"project_id":         lease.ProjectID,
		"items":              items,
		"total_scanned":      len(res.Hits),
		"scan_limit_reached": res.LimitReached,
		"truncated":          truncated,
	}, nil
}

func evaluateApplicability(ctx context.Context, ports Ports, projectID string, sources []memory.RecordSource) memory.ApplicabilityKind {
	var fileSources []memory.RecordSource
	for _, s := range sources {
		if s.Kind == memory.SourceFile {
			fileSources = append(fileSources, s)
		}
	}
	if len(fileSources) == 0 {
		return memory.ApplicabilityUnknown
	}
	if ports.SnapshotReader == nil || ports.SnapshotRefFor == nil {
		return memory.ApplicabilityUnknown
	}
	snapRef := ports.SnapshotRefFor(projectID)
	if snapRef == "" {
		return memory.ApplicabilityUnknown
	}
	paths := make([]string, len(fileSources))
	for i, s := range fileSources {
		paths[i] = s.Path
	}
	obs, err := ports.SnapshotReader.ObserveFiles(ctx, snapRef, paths)
	if err != nil || len(obs) != len(fileSources) {
		return memory.ApplicabilitySourceUnavailable
	}
	checks := make([]memory.SourceCheck, len(fileSources))
	for i, s := range fileSources {
		checks[i] = memory.SourceCheck{
			Source:       s,
			Observation:  obs[i].Observation,
			ObservedHash: obs[i].Hash,
		}
	}
	return memory.DecideApplicability(memory.ApplicabilityFacts{Sources: checks}).Kind
}

func handleProposeMemory(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.MemoryProposer == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		Category  string               `json:"category"`
		Content   string               `json:"content"`
		ProjectID string               `json:"project_id"`
		Sources   []rawMemorySourceArg `json:"sources"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.Content) == "" {
		return nil, &ToolError{Code: "invalid_arguments", Message: "content must not be empty"}
	}
	if lease.RunID == "" || lease.AttemptID == "" || lease.BaseCommit == "" {
		return nil, &ToolError{Code: "attempt_scope_required", Message: "proposing memory requires an active run, attempt, and base commit"}
	}
	category := normalizeProposedMemoryCategory(args.Category)
	sources := resolveProposedMemorySources(ctx, ports, lease.ProjectID, args.Sources)
	res, err := ports.MemoryProposer.CreateRecord(ctx, records.CreateRequest{
		Producer: memory.ProducerAgentProposal,
		Actor:    memory.ActorSystem,
		Author:   lease.BotID,
		Category: category,
		Content:  args.Content,
		Scope: memory.Scope{
			ProjectID:  lease.ProjectID,
			Visibility: memory.VisibilityAttempt,
			Origin:     memory.OriginAttempt,
			RunID:      lease.RunID,
			AttemptID:  lease.AttemptID,
			BaseCommit: lease.BaseCommit,
		},
		Sources: sources,
		Now:     ports.now(),
	})
	if err != nil {
		return nil, err
	}
	if res.Kind != memory.CreationAllowed {
		return nil, &ToolError{Code: string(res.Kind), Message: res.Reason}
	}
	return map[string]any{
		"record_id":    res.RecordID,
		"version_id":   res.VersionID,
		"content_hash": res.ContentHash,
		"status":       res.Status,
	}, nil
}

type rawMemorySourceArg struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
	Ref  string `json:"ref"`
	Hash string `json:"hash"`
}

func normalizeProposedMemoryCategory(raw string) memory.RecordCategory {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "decision", "architecture", "design", "tradeoff", "trade-off":
		return memory.CategoryDecision
	case "convention", "workflow", "style", "practice", "pattern":
		return memory.CategoryConvention
	case "constraint", "rule", "requirement", "limit", "invariant":
		return memory.CategoryConstraint
	case "fact":
		return memory.CategoryFact
	case "gotcha", "pitfall", "caveat", "trap", "bug", "warning":
		return memory.CategoryGotcha
	default:
		return memory.RecordCategory(strings.TrimSpace(raw))
	}
}

func resolveProposedMemorySources(ctx context.Context, ports Ports, projectID string, raw []rawMemorySourceArg) []memory.RecordSource {
	if len(raw) == 0 {
		return nil
	}
	var snapRef compose.SnapshotRef
	if ports.SnapshotReader != nil && ports.SnapshotRefFor != nil && strings.TrimSpace(projectID) != "" {
		snapRef = ports.SnapshotRefFor(projectID)
	}
	seenFiles := make(map[string]bool)
	out := make([]memory.RecordSource, 0, len(raw))
	for _, s := range raw {
		kind := memory.SourceKind(strings.ToLower(strings.TrimSpace(s.Kind)))
		path := strings.TrimSpace(s.Path)
		ref := strings.TrimSpace(s.Ref)
		hash := strings.ToLower(strings.TrimSpace(s.Hash))
		if kind == "" {
			if path != "" {
				kind = memory.SourceFile
			} else if ref != "" {
				kind = memory.SourceSpec
			} else {
				continue
			}
		}
		if kind == memory.SourceFile {
			if path == "" {
				path = ref
			}
			if path == "" || seenFiles[path] {
				continue
			}
			if !memory.ValidBlobHash(hash) && ports.SnapshotReader != nil && snapRef != "" {
				if obs, err := ports.SnapshotReader.ObserveFiles(ctx, snapRef, []string{path}); err == nil && len(obs) == 1 && memory.ValidBlobHash(obs[0].Hash) {
					hash = obs[0].Hash
				}
			}
			if memory.ValidBlobHash(hash) {
				seenFiles[path] = true
				out = append(out, memory.RecordSource{
					Kind:     memory.SourceFile,
					Path:     path,
					BlobHash: hash,
				})
				continue
			}
			// If the workspace file couldn't be hashed (e.g. deleted or outside
			// repo root), preserve provenance as a spec reference instead of
			// failing the entire proposal.
			out = append(out, memory.RecordSource{
				Kind: memory.SourceSpec,
				Ref:  path,
			})
			continue
		}
		switch kind {
		case memory.SourceSpec, memory.SourceEvent, memory.SourceAssignment:
			if ref == "" {
				ref = path
			}
			if ref == "" {
				continue
			}
			out = append(out, memory.RecordSource{
				Kind: kind,
				Ref:  ref,
			})
		default:
			if ref == "" {
				ref = path
			}
			if ref != "" {
				out = append(out, memory.RecordSource{
					Kind: memory.SourceSpec,
					Ref:  ref,
				})
			}
		}
	}
	return out
}
