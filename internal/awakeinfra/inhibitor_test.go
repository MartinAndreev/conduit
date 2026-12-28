package awakeinfra

import (
	"runtime"
	"testing"
)

func TestPlatformInhibitorApplyAndClose(t *testing.T) {
	inh := NewPlatformInhibitor()
	defer func() { _ = inh.Close() }()

	if !inh.Supported() {
		t.Skipf("sleep inhibitor %q not available on %s", inh.BackendName(), runtime.GOOS)
	}
	if err := inh.Apply(true, false); err != nil {
		t.Fatalf("Apply(true, false): %v", err)
	}
	// Idempotent re-apply.
	if err := inh.Apply(true, false); err != nil {
		t.Fatalf("second Apply(true, false): %v", err)
	}
	// Switch keepScreenOn.
	if err := inh.Apply(true, true); err != nil {
		t.Fatalf("Apply(true, true): %v", err)
	}
	// Disable.
	if err := inh.Apply(false, false); err != nil {
		t.Fatalf("Apply(false, false): %v", err)
	}
	// Idempotent close.
	if err := inh.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := inh.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}
