//go:build desktop && !darwin

package main

import (
	"context"
	"errors"
)

type nativeWebViewManager struct{}

func newNativeWebViewManager() *nativeWebViewManager                                   { return &nativeWebViewManager{} }
func (m *nativeWebViewManager) Available() bool                                        { return false }
func (m *nativeWebViewManager) SetContext(context.Context)                             {}
func (m *nativeWebViewManager) OpenTab(string, string) error                           { return errors.New("native webview unavailable on this platform") }
func (m *nativeWebViewManager) SetBounds(string, float64, float64, float64, float64, bool) {}
func (m *nativeWebViewManager) HideAll()                                               {}
func (m *nativeWebViewManager) Navigate(string, string) error                          { return errors.New("native webview unavailable") }
func (m *nativeWebViewManager) Back(string)                                            {}
func (m *nativeWebViewManager) Forward(string)                                         {}
func (m *nativeWebViewManager) Reload(string)                                          {}
func (m *nativeWebViewManager) CloseTab(string)                                        {}
func (m *nativeWebViewManager) CloseAll()                                              {}
func (m *nativeWebViewManager) ClearData(string) error                                 { return errors.New("native webview unavailable") }
func (m *nativeWebViewManager) SetAnnotateMode(string, bool)                           {}
func (m *nativeWebViewManager) Screenshot(string) (string, error)                      { return "", errors.New("native webview unavailable") }
