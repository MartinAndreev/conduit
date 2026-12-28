//go:build desktop && !darwin

package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

func pickNativeImageDataURL(ctx context.Context) (string, error) {
	if ctx == nil {
		return "", fmt.Errorf("desktop runtime unavailable")
	}
	selected, err := runtime.OpenFileDialog(ctx, runtime.OpenDialogOptions{
		Title: "Select Bot Photo",
		Filters: []runtime.FileFilter{
			{
				DisplayName: "Images (*.png, *.jpg, *.jpeg, *.webp, *.gif)",
				Pattern:     "*.png;*.jpg;*.jpeg;*.webp;*.gif",
			},
		},
	})
	if err != nil {
		return "", err
	}
	selected = strings.TrimSpace(selected)
	if selected == "" {
		return "", nil
	}
	info, err := os.Stat(selected)
	if err != nil {
		return "", err
	}
	const maxImageBytes = 10 << 20
	if info.Size() > maxImageBytes {
		return "", fmt.Errorf("image exceeds 10 MiB limit")
	}
	raw, err := os.ReadFile(selected)
	if err != nil {
		return "", err
	}
	mimeType := http.DetectContentType(raw)
	switch strings.ToLower(filepath.Ext(selected)) {
	case ".png":
		mimeType = "image/png"
	case ".jpg", ".jpeg":
		mimeType = "image/jpeg"
	case ".webp":
		mimeType = "image/webp"
	case ".gif":
		mimeType = "image/gif"
	}
	if !strings.HasPrefix(mimeType, "image/") {
		return "", fmt.Errorf("selected file is not a supported image (%s)", mimeType)
	}
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(raw), nil
}
