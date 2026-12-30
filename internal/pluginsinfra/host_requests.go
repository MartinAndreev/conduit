package pluginsinfra

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/plugins"
)

// RequestHandler answers a request of a plugin process. ctx ends with the
// process. An error that is no *plugins.RequestError counts as failed.
type RequestHandler func(ctx context.Context, method plugins.RequestMethod, params json.RawMessage) (any, error)

func requestProblem(err error) *rpcError {
	var problem *plugins.RequestError
	if !errors.As(err, &problem) {
		problem = &plugins.RequestError{Code: plugins.RequestFailed, Message: err.Error()}
	}
	code := rpcServerError
	if problem.Code == plugins.RequestUnknownMethod {
		code = rpcMethodNotFound
	}
	data, _ := json.Marshal(map[string]any{"code": problem.Code})
	return &rpcError{Code: code, Message: truncate(problem.Message, maxErrorChars), Data: data}
}

func tooManyRequests() *rpcError {
	return requestProblem(&plugins.RequestError{
		Code: plugins.RequestRateLimited, Message: fmt.Sprintf("more than %d requests at once", maxAnswering),
	})
}

// answerRequests lets the process of conn ask Conduit. The secrets that the
// process knows never leave it by this way.
func (h *ProcessHost) answerRequests(conn *rpcConn, secrets *redactor) {
	if h.onRequest == nil {
		return
	}
	conn.onRequest = func(method string, params json.RawMessage) (any, *rpcError) {
		ctx, cancel := conn.context()
		defer cancel()
		_ = lockscope.WithMutexLock(&h.mu, func() error {
			h.working++
			return nil
		})
		defer h.worked()
		clean, err := secrets.json(params)
		if err != nil {
			return nil, requestProblem(&plugins.RequestError{Code: plugins.RequestInvalidParams, Message: "the parameters are not valid JSON"})
		}
		answer, err := h.onRequest(ctx, plugins.RequestMethod(method), clean)
		if err != nil {
			return nil, requestProblem(err)
		}
		if answer == nil {
			answer = struct{}{}
		}
		return answer, nil
	}
}

// context lives as long as the process.
func (c *rpcConn) context() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		select {
		case <-c.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}
