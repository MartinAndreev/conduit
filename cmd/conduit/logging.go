package main

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
)

const maxDaemonLogBytes = 5 * 1024 * 1024 // 5 MiB

// rotatingRedactedLogWriter writes redacted log lines to <DataDir>/daemon.log
// with automatic single-generation rotation (<DataDir>/daemon.log.1) and 0600 permissions.
type rotatingRedactedLogWriter struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	file     *os.File
	size     int64
	redactor redaction.Policy
}

func newRotatingDaemonLogWriter(dataDir string) (*rotatingRedactedLogWriter, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	logPath := filepath.Join(dataDir, "daemon.log")
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	var sz int64
	if st, serr := f.Stat(); serr == nil {
		sz = st.Size()
	}
	return &rotatingRedactedLogWriter{
		path:     logPath,
		maxBytes: maxDaemonLogBytes,
		file:     f,
		size:     sz,
	}, nil
}

func (w *rotatingRedactedLogWriter) Write(p []byte) (int, error) {
	redacted := []byte(w.redactor.Redact(string(p)).Text)
	var writeErr error
	_ = lockscope.WithMutexLock(&w.mu, func() error {
		if w.file == nil {
			return nil
		}
		if w.size+int64(len(redacted)) > w.maxBytes {
			_ = w.file.Close()
			_ = os.Rename(w.path, w.path+".1")
			f, err := os.OpenFile(w.path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
			if err != nil {
				w.file = nil
				writeErr = err
				return nil
			}
			w.file = f
			w.size = 0
		}
		n, err := w.file.Write(redacted)
		w.size += int64(n)
		writeErr = err
		return nil
	})
	if writeErr != nil {
		return 0, writeErr
	}
	return len(p), nil
}

func (w *rotatingRedactedLogWriter) Close() error {
	var err error
	_ = lockscope.WithMutexLock(&w.mu, func() error {
		if w.file != nil {
			err = w.file.Close()
			w.file = nil
		}
		return nil
	})
	return err
}

// initDaemonLogger configures slog.Default() to write redacted JSON logs to
// <DataDir>/daemon.log so background errors, panics, and loop guards are diagnosable.
func initDaemonLogger(dataDir string, fallbackStderr io.Writer) io.Closer {
	w, err := newRotatingDaemonLogWriter(dataDir)
	if err != nil {
		if fallbackStderr != nil {
			fmt.Fprintf(fallbackStderr, "warning: could not open daemon log file: %v\n", err)
			slog.SetDefault(slog.New(slog.NewTextHandler(fallbackStderr, &slog.HandlerOptions{Level: slog.LevelInfo})))
		}
		return nil
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: slog.LevelInfo})))
	return w
}
