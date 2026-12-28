package tools

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	projectsvc "github.com/MartinAndreev/conduit/internal/projectstate/service"
)

func verificationTools() []ToolEntry {
	return []ToolEntry{
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolRecordVerification,
				Description:        "Record a verification check observation for the current thread (recorded as bot agent_claim).",
				RequiredCapability: mcp.CapVerificationRecord,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"kind":{"type":"string"},
						"status":{"type":"string"},
						"command":{"type":"string"},
						"exit_code":{"type":"integer"},
						"duration_ms":{"type":"integer"},
						"summary":{"type":"string"},
						"evidence_ref":{"type":"string"},
						"commit_sha":{"type":"string"},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"},
						"worktree_id":{"type":"string"}
					},
					"required":["kind","status","summary"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.ProjectWriter != nil },
			Execute:       handleRecordVerification,
		},
	}
}

func handleRecordVerification(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.ProjectWriter == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		Kind        string `json:"kind"`
		Status      string `json:"status"`
		Command     string `json:"command"`
		ExitCode    *int64 `json:"exit_code"`
		DurationMS  int64  `json:"duration_ms"`
		Summary     string `json:"summary"`
		EvidenceRef string `json:"evidence_ref"`
		CommitSHA   string `json:"commit_sha"`
		ProjectID   string `json:"project_id"`
		ThreadID    string `json:"thread_id"`
		WorktreeID  string `json:"worktree_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	now := ports.now()
	startedAt := now
	if args.DurationMS > 0 {
		startedAt = now.Add(-time.Duration(args.DurationMS) * time.Millisecond)
	}
	res, err := ports.ProjectWriter.RecordVerification(ctx, projectsvc.RecordVerificationRequest{
		ProjectID:       lease.ProjectID,
		ThreadID:        lease.ThreadID,
		WorktreeID:      lease.WorktreeID,
		CommitSHA:       strings.TrimSpace(args.CommitSHA),
		Kind:            projectstate.VerificationKind(strings.TrimSpace(args.Kind)),
		Status:          projectstate.VerificationStatus(strings.TrimSpace(args.Status)),
		Command:         args.Command,
		ExitCode:        args.ExitCode,
		DurationMS:      args.DurationMS,
		Summary:         args.Summary,
		EvidenceRef:     args.EvidenceRef,
		RecordedByActor: projectstate.ActorBot,
		RecordedByID:    lease.BotID,
		StartedAt:       startedAt,
		FinishedAt:      now,
	})
	if err != nil {
		return nil, mapProjectStateErr(err)
	}
	if res.Decision.Kind != projectstate.VerificationWriteAllowed {
		return nil, &ToolError{Code: string(res.Decision.Kind), Message: res.Decision.Reason}
	}
	return map[string]any{
		"verification": res.Run,
		"trust":        "agent_claim",
	}, nil
}
