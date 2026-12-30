package pluginsinfra

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/plugins"
)

const (
	maxAnswerBytes = 4 << 20
	// A line that does not end after this many bytes will not end at all.
	maxEndlessLineBytes = 256 << 20
	outboxSize          = 128
	maxAnswering        = 16

	rpcMethodNotFound = -32601
	rpcServerError    = -32000
)

var errEndlessLine = errors.New("a line of output does not end")

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcNotification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcReply struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type rpcMessage struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

type rpcAnswer struct {
	result   json.RawMessage
	err      *rpcError
	tooLarge bool
}

type rpcCall struct {
	id     int64
	method string
	answer chan rpcAnswer
}

// rpcConn is the JSON-RPC connection to one child process. It outlives neither
// the process nor a restart.
type rpcConn struct {
	stdin  io.WriteCloser
	outbox chan []byte
	// cancelNote is how this protocol tells the process that a call is given up.
	cancelNote func(id int64, reason string) rpcNotification
	onNotify   func(method string)
	// onRequest answers a request of the process. It runs apart from the reader,
	// so it may call the process and wait.
	onRequest func(method string, params json.RawMessage) (any, *rpcError)
	notice    func(string)
	// answering has one place for each request that is being answered.
	answering chan struct{}

	// ready is closed when the process may get calls from outside.
	ready     chan struct{}
	readyOnce sync.Once
	done      chan struct{}

	mu      sync.Mutex
	nextID  int64
	pending map[int64]*rpcCall
	failure error
}

func newRPCConn(stdin io.WriteCloser) *rpcConn {
	return &rpcConn{
		stdin:   stdin,
		outbox:  make(chan []byte, outboxSize),
		ready:   make(chan struct{}),
		done:    make(chan struct{}),
		pending: map[int64]*rpcCall{},

		answering: make(chan struct{}, maxAnswering),
		cancelNote: func(id int64, _ string) rpcNotification {
			return rpcNotification{JSONRPC: "2.0", Method: "$/cancel", Params: map[string]any{"id": id}}
		},
		onNotify: func(string) {},
		onRequest: func(method string, _ json.RawMessage) (any, *rpcError) {
			return nil, &rpcError{Code: rpcMethodNotFound, Message: "not supported: " + method}
		},
		notice: func(string) {},
	}
}

func (c *rpcConn) markReady() { c.readyOnce.Do(func() { close(c.ready) }) }

// fail ends all calls with err. The first error stays.
func (c *rpcConn) fail(err error) {
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		if c.failure == nil {
			c.failure = err
			close(c.done)
		}
		return nil
	})
}

// write sends the queued messages. It has its own goroutine, so that a process
// which does not read its stdin holds up no caller past their deadline.
func (c *rpcConn) write() {
	for {
		select {
		case <-c.done:
			return
		case message := <-c.outbox:
			if _, err := c.stdin.Write(message); err != nil {
				c.fail(fmt.Errorf("%w: write to its stdin: %w", plugins.ErrPluginCrashed, err))
				return
			}
		}
	}
}

func encodeMessage(message any) ([]byte, error) {
	raw, err := json.Marshal(message)
	if err != nil {
		return nil, &plugins.CallError{Code: plugins.CallInvalidParams, Message: "the message is not valid JSON", Cause: err}
	}
	return append(raw, '\n'), nil
}

// post queues a message only when there is room right now.
func (c *rpcConn) post(message any) error {
	raw, err := encodeMessage(message)
	if err != nil {
		return err
	}
	select {
	case c.outbox <- raw:
		return nil
	default:
		return errors.New("the plugin does not read its stdin")
	}
}

func (c *rpcConn) newCall(method string) *rpcCall {
	call := &rpcCall{method: method, answer: make(chan rpcAnswer, 1)}
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		c.nextID++
		call.id = c.nextID
		c.pending[call.id] = call
		return nil
	})
	return call
}

func (c *rpcConn) take(id int64) *rpcCall {
	var call *rpcCall
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		call = c.pending[id]
		delete(c.pending, id)
		return nil
	})
	return call
}

// begin queues a call without waiting, so its place among other calls is fixed.
func (c *rpcConn) begin(method string, params any) (*rpcCall, error) {
	call := c.newCall(method)
	if err := c.post(rpcRequest{JSONRPC: "2.0", ID: call.id, Method: method, Params: params}); err != nil {
		c.take(call.id)
		return nil, err
	}
	return call, nil
}

func (c *rpcConn) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	call := c.newCall(method)
	raw, err := encodeMessage(rpcRequest{JSONRPC: "2.0", ID: call.id, Method: method, Params: params})
	if err != nil {
		c.take(call.id)
		return nil, err
	}
	select {
	case c.outbox <- raw:
		return c.await(ctx, call)
	case <-ctx.Done():
		c.take(call.id)
		return nil, givenUp(ctx, method)
	case <-c.done:
		c.take(call.id)
		return nil, c.broken(method)
	}
}

func (c *rpcConn) await(ctx context.Context, call *rpcCall) (json.RawMessage, error) {
	defer c.take(call.id)
	select {
	case answer := <-call.answer:
		return answer.unpack(call.method)
	case <-c.done:
		select {
		case answer := <-call.answer:
			return answer.unpack(call.method)
		default:
			return nil, c.broken(call.method)
		}
	case <-ctx.Done():
		err := givenUp(ctx, call.method)
		if call.method != methodInitialize {
			_ = c.post(c.cancelNote(call.id, err.Error()))
		}
		return nil, err
	}
}

func givenUp(ctx context.Context, method string) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &plugins.CallError{Code: plugins.CallTimeout, Message: "the plugin did not answer " + method + " in time", Cause: ctx.Err()}
	}
	return &plugins.CallError{Code: plugins.CallCancelled, Message: "the call to " + method + " was cancelled", Cause: ctx.Err()}
}

// brokenBefore is broken for a call that was surely not sent.
func (c *rpcConn) brokenBefore(method string) error {
	err := c.broken(method)
	if call := (*plugins.CallError)(nil); errors.As(err, &call) {
		call.Cause = errors.Join(plugins.ErrCallNotSent, call.Cause)
	}
	return err
}

func (c *rpcConn) broken(method string) error {
	var cause error
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		cause = c.failure
		return nil
	})
	code := plugins.CallCrashed
	if errors.Is(cause, plugins.ErrPluginNotRunning) {
		code = plugins.CallUnavailable
	}
	return &plugins.CallError{Code: code, Message: fmt.Sprintf("%s failed: %v", method, cause), Cause: cause}
}

func (a rpcAnswer) unpack(method string) (json.RawMessage, error) {
	switch {
	case a.tooLarge:
		return nil, &plugins.CallError{
			Code:    plugins.CallAnswerTooLarge,
			Message: fmt.Sprintf("the answer to %s is over %d MB", method, maxAnswerBytes>>20),
		}
	case a.err != nil:
		return nil, &plugins.CallError{
			Code: plugins.CallFailed, Message: cmp.Or(a.err.Message, method+" failed without a message"), RPCCode: a.err.Code, Data: a.err.Data,
		}
	}
	return a.result, nil
}

// read handles the output of the process until it ends.
func (c *rpcConn) read(stdout io.Reader) error {
	return readLines(stdout, maxAnswerBytes, func(line []byte, rest *envelopeScanner) {
		if rest != nil {
			if call := c.takeByID([]byte(rest.id)); call != nil && !rest.hasMethod {
				call.answer <- rpcAnswer{tooLarge: true}
				return
			}
			c.notice("[protocol] a message over the size limit was ignored")
			return
		}
		if line = bytes.TrimSpace(line); len(line) == 0 {
			return
		}
		messages := make([]rpcMessage, 1)
		var err error
		if line[0] == '[' {
			err = json.Unmarshal(line, &messages)
		} else {
			err = json.Unmarshal(line, &messages[0])
		}
		if err != nil {
			c.notice("[protocol] malformed json-rpc output ignored")
			return
		}
		for _, message := range messages {
			c.handle(message)
		}
	})
}

// answer waits until its reply can be sent, or the process would wait for it for
// ever. The number of answers that wait is bounded by answering.
func (c *rpcConn) answer(message rpcMessage) {
	result, problem := c.onRequest(message.Method, message.Params)
	raw, err := encodeMessage(rpcReply{JSONRPC: "2.0", ID: message.ID, Result: result, Error: problem})
	if err != nil {
		c.reply(message.ID, nil, &rpcError{Code: rpcServerError, Message: "the answer could not be written"})
		return
	}
	select {
	case c.outbox <- raw:
	case <-c.done:
	}
}

// reply is for the reader, which must never wait for the process.
func (c *rpcConn) reply(id json.RawMessage, result any, problem *rpcError) {
	if err := c.post(rpcReply{JSONRPC: "2.0", ID: id, Result: result, Error: problem}); err != nil {
		c.notice("[protocol] a request of the plugin was not answered: " + err.Error())
	}
}

func (c *rpcConn) takeByID(raw []byte) *rpcCall {
	id, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil {
		return nil
	}
	return c.take(id)
}

func (c *rpcConn) handle(message rpcMessage) {
	hasID := len(message.ID) > 0 && string(message.ID) != "null"
	switch {
	case message.Method != "" && hasID:
		select {
		case c.answering <- struct{}{}:
			go func() {
				defer func() { <-c.answering }()
				c.answer(message)
			}()
		default:
			c.reply(message.ID, nil, tooManyRequests())
		}
	case message.Method != "":
		c.onNotify(message.Method)
	default:
		// No call: the answer came after its call was given up.
		if call := c.takeByID(message.ID); call != nil {
			call.answer <- rpcAnswer{result: message.Result, err: message.Error}
		}
	}
}

// readLines passes on each line of up to limit bytes. Of a longer line only the
// envelope is passed on, and none of it is kept in memory.
func readLines(r io.Reader, limit int, handle func(line []byte, tooLong *envelopeScanner)) error {
	reader := bufio.NewReaderSize(r, 64<<10)
	var (
		line    []byte
		tooLong *envelopeScanner
		size    int
	)
	for {
		part, err := reader.ReadSlice('\n')
		size += len(part)
		if tooLong == nil && size > limit {
			tooLong = &envelopeScanner{}
			tooLong.write(line)
			line = nil
		}
		if tooLong != nil {
			tooLong.write(part)
		} else {
			line = append(line, part...)
		}
		if size > maxEndlessLineBytes {
			return errEndlessLine
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if size > 0 {
			handle(line, tooLong)
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		line, tooLong, size = nil, nil, 0
	}
}

// envelopeScanner finds the id of a JSON-RPC message that is too large to keep.
type envelopeScanner struct {
	id        string
	hasMethod bool

	depth    int
	inString bool
	escaped  bool
	token    []byte
	key      string
}

func (s *envelopeScanner) write(part []byte) {
	for _, b := range part {
		s.next(b)
	}
}

func (s *envelopeScanner) next(b byte) {
	if s.inString {
		switch {
		case s.escaped:
			s.escaped = false
		case b == '\\':
			s.escaped = true
		case b == '"':
			s.inString = false
			return
		}
		s.keep(b)
		return
	}
	switch b {
	case '"':
		s.inString = true
	case '{', '[':
		s.depth++
	case '}', ']':
		s.endValue()
		s.depth--
	case ',':
		s.endValue()
	case ':':
		if s.depth == 1 {
			s.key, s.token = string(s.token), s.token[:0]
		}
	case ' ', '\t', '\r', '\n':
	default:
		s.keep(b)
	}
}

func (s *envelopeScanner) keep(b byte) {
	if s.depth == 1 && len(s.token) < 24 {
		s.token = append(s.token, b)
	}
}

func (s *envelopeScanner) endValue() {
	if s.depth != 1 {
		return
	}
	switch s.key {
	case "id":
		s.id = string(s.token)
	case "method":
		s.hasMethod = true
	}
	s.key, s.token = "", s.token[:0]
}
