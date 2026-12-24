//go:build desktop && !darwin

package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

func pickNativeDirectory(ctx context.Context) (string, error) {
	if ctx == nil {
		return "", fmt.Errorf("desktop runtime unavailable")
	}
	selected, err := runtime.OpenDirectoryDialog(ctx, runtime.OpenDialogOptions{
		Title:                "Select Project Folder",
		CanCreateDirectories: true,
	})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(selected), nil
}
