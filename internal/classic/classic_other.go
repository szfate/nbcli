//go:build !windows

package classic

import (
	"errors"

	"github.com/szfate/nbcli/internal/b2pro"
)

// Paired returns no devices on this system.
func Paired() ([]Device, error) { return []Device{}, nil }

// Connect is not available on this system.
func Connect(Device) (b2pro.Transport, error) {
	return nil, errors.New("connecting over Bluetooth Classic is only supported on Windows")
}
