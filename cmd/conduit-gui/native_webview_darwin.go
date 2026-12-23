//go:build desktop && darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#include <stdlib.h>
#include "native_webview_darwin.h"
*/
import "C"
import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/MartinAndreev/conduit/internal/browser/rules"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type nativeScreenshotResult struct {
	base64 string
	err    error
}

type nativeWebViewManager struct {
	mu      sync.Mutex
	appCtx  context.Context
	nextReq atomic.Int64
	pending map[int64]chan nativeScreenshotResult
}

var globalNativeWebView = &nativeWebViewManager{
	pending: make(map[int64]chan nativeScreenshotResult),
}

func newNativeWebViewManager() *nativeWebViewManager {
	return globalNativeWebView
}

func (m *nativeWebViewManager) Available() bool { return true }

func (m *nativeWebViewManager) SetContext(ctx context.Context) {
	m.mu.Lock()
	m.appCtx = ctx
	m.mu.Unlock()
}

func (m *nativeWebViewManager) context() context.Context {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.appCtx
}

func (m *nativeWebViewManager) OpenTab(tabID, rawURL string) error {
	normalized, ok := rules.NormalizeURL(rawURL)
	if !ok {
		return errors.New("invalid or disallowed browser url")
	}
	cID := C.CString(tabID)
	cURL := C.CString(normalized)
	defer C.free(unsafe.Pointer(cID))
	defer C.free(unsafe.Pointer(cURL))
	C.conduitWebViewOpenTab(cID, cURL)
	return nil
}

func (m *nativeWebViewManager) SetBounds(tabID string, x, y, w, h float64, visible bool) {
	cID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cID))
	C.conduitWebViewSetBounds(cID, C.double(x), C.double(y), C.double(w), C.double(h), C.bool(visible))
}

func (m *nativeWebViewManager) HideAll() {
	C.conduitWebViewHideAll()
}

func (m *nativeWebViewManager) Navigate(tabID, rawURL string) error {
	normalized, ok := rules.NormalizeURL(rawURL)
	if !ok {
		return errors.New("invalid or disallowed browser url")
	}
	cID := C.CString(tabID)
	cURL := C.CString(normalized)
	defer C.free(unsafe.Pointer(cID))
	defer C.free(unsafe.Pointer(cURL))
	C.conduitWebViewNavigate(cID, cURL)
	return nil
}

func (m *nativeWebViewManager) Back(tabID string) {
	cID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cID))
	C.conduitWebViewBack(cID)
}

func (m *nativeWebViewManager) Forward(tabID string) {
	cID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cID))
	C.conduitWebViewForward(cID)
}

func (m *nativeWebViewManager) Reload(tabID string) {
	cID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cID))
	C.conduitWebViewReload(cID)
}

func (m *nativeWebViewManager) CloseTab(tabID string) {
	cID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cID))
	C.conduitWebViewCloseTab(cID)
}

func (m *nativeWebViewManager) CloseAll() {
	C.conduitWebViewCloseAll()
}

func (m *nativeWebViewManager) ClearData(tabID string) error {
	cID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cID))
	C.conduitWebViewClearData(cID)
	return nil
}

func (m *nativeWebViewManager) SetAnnotateMode(tabID string, enabled bool) {
	cID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cID))
	C.conduitWebViewSetAnnotateMode(cID, C.bool(enabled))
}

func (m *nativeWebViewManager) Screenshot(tabID string) (string, error) {
	reqID := m.nextReq.Add(1)
	ch := make(chan nativeScreenshotResult, 1)
	m.mu.Lock()
	m.pending[reqID] = ch
	m.mu.Unlock()

	cID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cID))
	C.conduitWebViewTakeScreenshot(cID, C.longlong(reqID))

	select {
	case res := <-ch:
		return res.base64, res.err
	case <-time.After(6 * time.Second):
		m.mu.Lock()
		delete(m.pending, reqID)
		m.mu.Unlock()
		return "", errors.New("timed out capturing native browser screenshot")
	}
}

//export goNativeWebViewStateChanged
func goNativeWebViewStateChanged(tabID, title, url *C.char, loading, canBack, canFwd C.int) {
	ctx := globalNativeWebView.context()
	if ctx == nil {
		return
	}
	tid := C.GoString(tabID)
	tTitle := C.GoString(title)
	rawURL := C.GoString(url)
	isLoading := loading != 0
	back := canBack != 0
	fwd := canFwd != 0
	go func() {
		cleanURL, _ := rules.RedactURL(rawURL, redaction.Policy{})
		runtime.EventsEmit(ctx, "native-browser:state", map[string]any{
			"tab_id":         tid,
			"title":          tTitle,
			"url":            cleanURL,
			"loading":        isLoading,
			"can_go_back":    back,
			"can_go_forward": fwd,
		})
	}()
}

//export goNativeWebViewNewTabRequest
func goNativeWebViewNewTabRequest(url *C.char) {
	ctx := globalNativeWebView.context()
	if ctx == nil {
		return
	}
	u := C.GoString(url)
	go runtime.EventsEmit(ctx, "native-browser:new-tab", map[string]any{
		"url": u,
	})
}

//export goNativeWebViewLogMessage
func goNativeWebViewLogMessage(tabID, jsonPayload *C.char) {
	ctx := globalNativeWebView.context()
	if ctx == nil {
		return
	}
	tid := C.GoString(tabID)
	payload := C.GoString(jsonPayload)
	go func() {
		var entry map[string]any
		if json.Unmarshal([]byte(payload), &entry) != nil {
			return
		}
		policy := redaction.Policy{}
		redactions := 0
		if text, ok := entry["text"].(string); ok {
			clean, n := rules.RedactText(text, policy)
			entry["text"] = clean
			redactions += n
		}
		if u, ok := entry["url"].(string); ok {
			clean, n := rules.RedactURL(u, policy)
			entry["url"] = clean
			redactions += n
		}
		if rawHdrs, ok := entry["headers"].(map[string]any); ok && len(rawHdrs) > 0 {
			hdrStrs := make(map[string]string, len(rawHdrs))
			for k, v := range rawHdrs {
				if s, ok := v.(string); ok {
					hdrStrs[k] = s
				}
			}
			cleanHdrs, n := rules.RedactHeaders(hdrStrs, policy)
			entry["headers"] = cleanHdrs
			redactions += n
		}
		entry["tab_id"] = tid
		entry["redaction_count"] = redactions
		entry["timestamp"] = time.Now().UTC().Format(time.RFC3339Nano)
		runtime.EventsEmit(ctx, "native-browser:log", entry)
	}()
}

//export goNativeWebViewElementPicked
func goNativeWebViewElementPicked(tabID, jsonPayload, base64PNG *C.char) {
	ctx := globalNativeWebView.context()
	if ctx == nil {
		return
	}
	tid := C.GoString(tabID)
	payload := C.GoString(jsonPayload)
	img := C.GoString(base64PNG)
	go func() {
		var entry map[string]any
		if json.Unmarshal([]byte(payload), &entry) != nil {
			return
		}
		policy := redaction.Policy{}
		redactions := 0
		if u, ok := entry["url"].(string); ok {
			clean, n := rules.RedactURL(u, policy)
			entry["url"] = clean
			redactions += n
		}
		if html, ok := entry["html_snippet"].(string); ok {
			clean, n := rules.RedactText(html, policy)
			entry["html_snippet"] = clean
			redactions += n
		}
		entry["tab_id"] = tid
		entry["redaction_count"] = redactions
		entry["screenshot_base64"] = img
		runtime.EventsEmit(ctx, "native-browser:element-picked", entry)
	}()
}

//export goNativeWebViewAnnotateCancelled
func goNativeWebViewAnnotateCancelled(tabID *C.char) {
	ctx := globalNativeWebView.context()
	if ctx == nil {
		return
	}
	tid := C.GoString(tabID)
	go runtime.EventsEmit(ctx, "native-browser:annotate-cancelled", map[string]any{"tab_id": tid})
}

//export goNativeWebViewScreenshotDone
func goNativeWebViewScreenshotDone(reqID C.longlong, base64PNG, errMsg *C.char) {
	globalNativeWebView.mu.Lock()
	ch := globalNativeWebView.pending[int64(reqID)]
	delete(globalNativeWebView.pending, int64(reqID))
	globalNativeWebView.mu.Unlock()
	if ch == nil {
		return
	}
	if errMsg != nil {
		ch <- nativeScreenshotResult{err: errors.New(C.GoString(errMsg))}
		return
	}
	ch <- nativeScreenshotResult{base64: C.GoString(base64PNG)}
}
