package biometric

import (
	"context"

	"github.com/mktdp/core/internal/models"
)

// BiometricProvider is the platform-agnostic interface for fingerprint operations
// Implementations:
//   - Linux: fprintd via DBus
//   - Windows: Windows Biometric Framework (WBF) via syscalls
//   - macOS: Touch ID (future)
type BiometricProvider interface {
	// Initialize prepares the provider and connects to the underlying system
	Initialize(ctx context.Context) error

	// Close releases resources
	Close() error

	// GetStatus returns current device status and capabilities
	GetStatus(ctx context.Context) (*models.StatusResponse, error)

	// EnrollStart begins enrollment for a user and finger
	// Blocks until enrollment completes or context is cancelled
	// Progress is sent via the progress channel
	EnrollStart(ctx context.Context, username, finger string, progress chan<- models.EnrollProgress) error

	// EnrollStop cancels an in-progress enrollment
	EnrollStop(ctx context.Context) error

	// VerifyStart begins verification for a user
	// Blocks until verification completes or context is cancelled
	// Progress is sent via the progress channel
	VerifyStart(ctx context.Context, username string, progress chan<- models.VerifyProgress) error

	// VerifyStop cancels an in-progress verification
	VerifyStop(ctx context.Context) error

	// Identify scans a fingerprint and returns the matched user
	// This may not be supported on all platforms
	Identify(ctx context.Context, progress chan<- models.VerifyProgress) (username, finger string, err error)

	// ListEnrolledFingers returns all enrolled fingerprints for a user
	ListEnrolledFingers(ctx context.Context, username string) ([]string, error)

	// DeleteEnrolledFinger removes an enrolled fingerprint
	DeleteEnrolledFinger(ctx context.Context, username, finger string) error

	// GetDeviceInfo returns platform-specific device information
	GetDeviceInfo(ctx context.Context) (map[string]interface{}, error)
}

// Config holds configuration for the biometric provider
type Config struct {
	// Platform is detected automatically but can be overridden for testing
	Platform string

	// Linux-specific config
	DBusSessionAddress string // defaults to DBUS_SESSION_BUS_ADDRESS env var
	FprintDevicePath   string // defaults to auto-detect first device

	// Windows-specific config (future)
	// WBF settings would go here

	// Timeouts and limits
	EnrollTimeout  int // seconds, 0 = no timeout
	VerifyTimeout  int // seconds, 0 = no timeout
	MaxConcurrency int // max concurrent operations, default 1
}

// NewProvider creates a platform-specific biometric provider
func NewProvider(cfg *Config) (BiometricProvider, error) {
	if cfg == nil {
		cfg = &Config{}
	}

	// Platform detection and provider selection
	switch cfg.Platform {
	case "linux", "":
		return newLinuxProvider(cfg)
	case "windows":
		// return newWindowsProvider(cfg) // future implementation
		panic("Windows provider not yet implemented")
	case "darwin":
		// return newDarwinProvider(cfg) // future implementation
		panic("macOS provider not yet implemented")
	default:
		panic("unsupported platform: " + cfg.Platform)
	}
}
