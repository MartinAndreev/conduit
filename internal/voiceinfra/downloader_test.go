package voiceinfra

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MartinAndreev/conduit/internal/voice"
)

func TestDownloaderExtractsTarGzAndMarksInstalled(t *testing.T) {
	var archiveBuf bytes.Buffer
	gz := gzip.NewWriter(&archiveBuf)
	tw := tar.NewWriter(gz)
	files := map[string]string{
		"model-dir/bg_BG-dimitar-medium.onnx": "fake-onnx",
		"model-dir/tokens.txt":                "a 0\nb 1\n",
	}
	for name, content := range files {
		hdr := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	_ = tw.Close()
	_ = gz.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(archiveBuf.Bytes())
	}))
	defer srv.Close()

	dir := t.TempDir()
	dl := NewDownloader(dir)
	spec := voice.ModelSpec{
		ID:          string(voice.TTSModelPiperBG),
		Kind:        voice.ModelKindTTS,
		DownloadURL: srv.URL + "/model.tar.gz",
		ArchiveType: "tar.gz",
	}
	if dl.IsInstalled(spec) {
		t.Fatal("expected model not installed before download")
	}

	var completed bool
	if err := dl.Download(context.Background(), spec, func(status string, _, _ int64, pct int) {
		if status == "completed" && pct == 100 {
			completed = true
		}
	}); err != nil {
		t.Fatalf("Download failed: %v", err)
	}
	if !completed {
		t.Fatal("expected completed progress callback")
	}
	if !dl.IsInstalled(spec) {
		t.Fatal("expected model installed after download")
	}

	// Migrate to a new directory and verify source cleaned + destination installed.
	dstDir := t.TempDir()
	if err := dl.Migrate(context.Background(), dir, dstDir); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}
	dl.SetDataDir(dstDir)
	if !dl.IsInstalled(spec) {
		t.Fatal("expected model installed at destination after Migrate")
	}
	if NewDownloader(dir).IsInstalled(spec) {
		t.Fatal("expected old model directory removed after Migrate")
	}

	// Delete removes the installed model cleanly.
	if err := dl.Delete(spec); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if dl.IsInstalled(spec) {
		t.Fatal("expected model uninstalled after Delete")
	}
}
