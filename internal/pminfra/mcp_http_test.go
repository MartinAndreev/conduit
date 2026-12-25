package pminfra

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

func TestLinearProviderMCPModeLifecycle(t *testing.T) {
	ctx := context.Background()
	var initCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer lin_mcp_oauth_token_123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req struct {
			ID     any            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode rpc: %v", err)
		}
		switch req.Method {
		case "initialize":
			initCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  map[string]any{"protocolVersion": "2025-03-26"},
			})
		case "tools/call":
			name, _ := req.Params["name"].(string)
			args, _ := req.Params["arguments"].(map[string]any)
			switch name {
			case "ListIssues":
				view, ok := args["view"].(map[string]any)
				if !ok || view["type"] != "All" {
					t.Fatalf("expected view={type:All}, got %#v", args["view"])
				}
				if lim, ok := args["limit"].(float64); !ok || lim <= 0 || lim > 50 {
					t.Fatalf("Linear MCP ListIssues requires 1 <= limit <= 50, got %#v", args["limit"])
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result": map[string]any{
						"structuredContent": map[string]any{
							"issues": []map[string]any{
								{
									"id":          "issue-uuid-1",
									"identifier":  "CON-27",
									"title":       "OAuth integrations via MCP",
									"description": "Use remote MCP endpoint",
									"status":      "In Review",
									"priority":    "High",
									"team":        map[string]any{"id": "t1", "key": "CON", "name": "Conduit"},
									"project":     map[string]any{"id": "p1", "name": "Go Rewrite"},
									"assignee":    map[string]any{"id": "u1", "name": "Martin"},
									"labels":      []map[string]any{{"id": "l1", "name": "oauth"}},
								},
								{
									"id":         "issue-uuid-2",
									"identifier": "CON-99",
									"title":      "Trashed issue",
									"status":     "Backlog",
									"trashed":    true,
								},
							},
						},
					},
				})
			case "QueryIssueActivity":
				w.Header().Set("Content-Type", "text/event-stream")
				payload, _ := json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result": map[string]any{
						"structuredContent": map[string]any{
							"issues": []map[string]any{
								{
									"id": "issue-uuid-1",
									"comments": []map[string]any{
										{
											"id":        "cmt-mcp-1",
											"body":      "MCP comment synced",
											"createdAt": "2026-12-25T15:00:00Z",
											"user":      map[string]any{"name": "Martin"},
										},
									},
								},
							},
						},
					},
				})
				_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", payload)
			case "PostComment":
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result": map[string]any{
						"structuredContent": map[string]any{
							"comment": map[string]any{
								"id":        "cmt-mcp-2",
								"body":      args["body"],
								"createdAt": "2026-12-25T15:05:00Z",
							},
						},
					},
				})
			default:
				t.Fatalf("unexpected MCP tool %q", name)
			}
		default:
			t.Fatalf("unexpected MCP method %q", req.Method)
		}
	}))
	defer srv.Close()

	provider := NewLinearProvider(LinearOptions{
		ResolveAuth: func(context.Context) (LinearAuth, error) {
			return LinearAuth{
				Token:       "lin_mcp_oauth_token_123",
				MCPEndpoint: srv.URL,
			}, nil
		},
	})

	info, err := provider.ProviderInfo(ctx)
	if err != nil || !info.Healthy {
		t.Fatalf("expected healthy linear MCP provider, got info=%+v err=%v", info, err)
	}

	stories, err := provider.ListStories(ctx, plugins.StoryFilter{Limit: 100})
	if err != nil || len(stories) != 1 {
		t.Fatalf("ListStories MCP: err=%v stories=%+v", err, stories)
	}
	if stories[0].Key != "CON-27" || stories[0].StatusKind != "in_review" || stories[0].Priority != 2 || stories[0].URL != "https://linear.app/issue/CON-27" {
		t.Fatalf("unexpected linear MCP story: %+v", stories[0])
	}

	cmts, err := provider.ListComments(ctx, "CON-27")
	if err != nil || len(cmts) != 1 || cmts[0].Body != "MCP comment synced" {
		t.Fatalf("ListComments MCP (SSE): err=%v cmts=%+v", err, cmts)
	}

	posted, err := provider.AddComment(ctx, "CON-27", "Looks great")
	if err != nil || posted.ID != "cmt-mcp-2" || posted.Body != "Looks great" {
		t.Fatalf("AddComment MCP: err=%v posted=%+v", err, posted)
	}
	if initCalls.Load() != 1 {
		t.Fatalf("expected initialize to be cached once, got %d calls", initCalls.Load())
	}
}

func TestJiraProviderMCPModeSessionDiscoveryBoundedJQLAndReinit(t *testing.T) {
	ctx := context.Background()
	var initCount atomic.Int32
	var expiredOnce atomic.Bool
	var capturedJQL string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer atlassian_mcp_oauth_token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req struct {
			ID     any            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode rpc: %v", err)
		}
		switch req.Method {
		case "initialize":
			n := initCount.Add(1)
			w.Header().Set("Mcp-Session-Id", fmt.Sprintf("sid-%d", n))
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  map[string]any{"protocolVersion": "2025-03-26"},
			})
		case "tools/call":
			sid := r.Header.Get("Mcp-Session-Id")
			if sid == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			name, _ := req.Params["name"].(string)
			args, _ := req.Params["arguments"].(map[string]any)
			if name == "searchJiraIssuesUsingJql" && !expiredOnce.Swap(true) {
				// Simulate expired session ID -> client must re-initialize and retry once.
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":"session expired"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			var textPayload any
			switch name {
			case "getAccessibleAtlassianResources":
				textPayload = []map[string]any{
					{
						"id":     "cloud-abc-123",
						"url":    "https://bulmaroffice.atlassian.net",
						"name":   "bulmaroffice",
						"scopes": []string{"read:jira-work", "write:jira-work"},
					},
				}
			case "searchJiraIssuesUsingJql":
				if args["cloudId"] != "cloud-abc-123" {
					t.Fatalf("unexpected cloudId: %v", args["cloudId"])
				}
				capturedJQL, _ = args["jql"].(string)
				textPayload = map[string]any{
					"issues": []map[string]any{
						{
							"id":  "20001",
							"key": "BUL-12",
							"fields": map[string]any{
								"summary":     "Sync Jira via Remote MCP",
								"description": "Markdown description from MCP",
								"status": map[string]any{
									"name":           "In Progress",
									"statusCategory": map[string]any{"key": "indeterminate"},
								},
								"priority": map[string]any{"name": "High"},
								"assignee": map[string]any{"displayName": "Martin"},
								"project":  map[string]any{"key": "BUL", "name": "Bulmar"},
								"updated":  "2026-12-25T14:00:00Z",
							},
						},
					},
				}
			case "getTransitionsForJiraIssue":
				textPayload = map[string]any{
					"transitions": []map[string]any{
						{
							"id":   "41",
							"name": "Done",
							"to": map[string]any{
								"name":           "Done",
								"statusCategory": map[string]any{"key": "done"},
							},
						},
					},
				}
			case "transitionJiraIssue":
				textPayload = map[string]any{"ok": true}
			case "getJiraIssue":
				textPayload = map[string]any{
					"id":  "20001",
					"key": "BUL-12",
					"fields": map[string]any{
						"summary": "Sync Jira via Remote MCP",
						"status": map[string]any{
							"name":           "Done",
							"statusCategory": map[string]any{"key": "done"},
						},
					},
				}
			default:
				t.Fatalf("unexpected Atlassian MCP tool %q", name)
			}
			encoded, _ := json.Marshal(textPayload)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"content": []map[string]any{{"type": "text", "text": string(encoded)}},
				},
			})
		}
	}))
	defer srv.Close()

	provider := NewJiraProvider(JiraOptions{
		ResolveCredential: func(context.Context) (JiraCredential, error) {
			return JiraCredential{
				Token:       "atlassian_mcp_oauth_token",
				MCPEndpoint: srv.URL,
			}, nil
		},
	})

	// Even with empty BaseURL, Jira MCP mode must report Healthy: true!
	info, err := provider.ProviderInfo(ctx)
	if err != nil || !info.Healthy {
		t.Fatalf("expected healthy Jira MCP provider, got info=%+v err=%v", info, err)
	}

	stories, err := provider.ListStories(ctx, plugins.StoryFilter{Limit: 100})
	if err != nil || len(stories) != 1 {
		t.Fatalf("Jira ListStories MCP: err=%v stories=%+v", err, stories)
	}
	if !strings.Contains(capturedJQL, "updated >= -365d") {
		t.Fatalf("expected bounded JQL query, got %q", capturedJQL)
	}
	if stories[0].Key != "BUL-12" || stories[0].URL != "https://bulmaroffice.atlassian.net/browse/BUL-12" || stories[0].Description != "Markdown description from MCP" {
		t.Fatalf("unexpected Jira MCP story: %+v", stories[0])
	}
	if initCount.Load() != 2 {
		t.Fatalf("expected automatic session re-init after 404 (2 init calls), got %d", initCount.Load())
	}

	moved, err := provider.TransitionStory(ctx, "BUL-12", "done")
	if err != nil || moved.StatusKind != "done" {
		t.Fatalf("Jira TransitionStory MCP: err=%v moved=%+v", err, moved)
	}
}
