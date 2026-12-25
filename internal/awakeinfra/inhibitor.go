// Package awakeinfra provides a cross-platform OS sleep-prevention adapter
// (macOS caffeinate, Linux systemd-inhibit, Windows SetThreadExecutionState)
// with bounded, leak-free teardown on daemon shutdown (CON-26).
package awakeinfra

// Inhibitor controls the host OS sleep-prevention mechanism.
type Inhibitor interface {
	// Apply reconciles the OS sleep inhibitor to the desired active &
	// keepScreenOn state. Implementations must be idempotent and thread-safe.
	Apply(active bool, keepScreenOn bool) error
	// Supported reports whether this OS environment has a working sleep inhibitor.
	Supported() bool
	// BackendName returns a short human-readable identifier for the OS backend.
	BackendName() string
	// Close unconditionally releases any held OS sleep assertion.
	Close() error
}

// NewPlatformInhibitor returns the OS-appropriate sleep inhibitor implementation.
func NewPlatformInhibitor() Inhibitor {
	return newPlatformInhibitor()
}
