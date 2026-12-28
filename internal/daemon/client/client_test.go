package client_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/daemon/client"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestClientBearerAuthAndErrorDecoding(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if gotAuth != "Bearer expected-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]string{"code": "unauthorized", "message": "bad token"},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(domain.HealthStatus{
			InstanceID: "daemon-unit",
			State:      domain.StateRunning,
			HeadCursor: 7,
		})
	}))
	defer srv.Close()

	bad, err := client.New(domain.RuntimeInfo{HTTPURL: srv.URL, AuthToken: "wrong"}, client.Options{})
	if err != nil {
		t.Fatalf("client.New bad: %v", err)
	}
	defer bad.Close()
	_, err = bad.Health(context.Background())
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized || apiErr.Code != "unauthorized" {
		t.Fatalf("expected structured 401 APIError, got %v", err)
	}

	good, err := client.New(domain.RuntimeInfo{HTTPURL: srv.URL, AuthToken: "expected-token"}, client.Options{})
	if err != nil {
		t.Fatalf("client.New good: %v", err)
	}
	defer good.Close()
	health, err := good.Health(context.Background())
	if err != nil || health.InstanceID != "daemon-unit" || health.HeadCursor != 7 {
		t.Fatalf("Health = %+v err=%v", health, err)
	}
}

func TestClientReconnectEventsTracksCursorAndInstanceID(t *testing.T) {
	var seenQueries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenQueries = append(seenQueries, r.URL.RawQuery)
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		_ = wsjson.Write(ctx, conn, domain.Envelope{
			Cursor:     12,
			InstanceID: "daemon-track",
			Kind:       "approval.requested",
			Payload:    json.RawMessage(`{}`),
		})
		_ = conn.Close(websocket.StatusNormalClosure, "done")
	}))
	defer srv.Close()

	c, err := client.New(domain.RuntimeInfo{HTTPURL: srv.URL, AuthToken: "tok"}, client.Options{})
	if err != nil {
		t.Fatalf("client.New: %v", err)
	}
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	s1, err := c.SubscribeEvents(ctx, client.SubscribeOptions{})
	if err != nil {
		t.Fatalf("SubscribeEvents: %v", err)
	}
	env, err := s1.Next(ctx)
	if err != nil || env.Cursor != 12 {
		t.Fatalf("Next = %+v err=%v", env, err)
	}
	if s1.LastCursor() != 12 || s1.InstanceID() != "daemon-track" {
		t.Fatalf("stream state = (cursor=%d, inst=%q), want (12, daemon-track)", s1.LastCursor(), s1.InstanceID())
	}
	_ = s1.Close()

	s2, err := c.ReconnectEvents(ctx, s1, false)
	if err != nil {
		t.Fatalf("ReconnectEvents: %v", err)
	}
	_ = s2.Close()

	if len(seenQueries) != 2 || seenQueries[1] != "after=12&instance_id=daemon-track" {
		t.Fatalf("unexpected reconnect query params: %v", seenQueries)
	}
}
