// Package classic connects to a paired label printer over Bluetooth Classic
// (a serial link on an RFCOMM channel) and exposes it as a b2pro.Transport.
// Only Windows is supported; elsewhere no paired printers are reported.
package classic

import (
	"fmt"
	"strings"
)

const (
	namePrefix = "B2 Pro"
	channel    = 1 // RFCOMM channel of the printer's serial service
)

// Device is a printer paired with this computer. It may be off or out of range.
type Device struct {
	Name    string `json:"name"`
	Address string `json:"address"`

	addr uint64
}

func newDevice(name string, addr uint64) Device {
	var parts [6]string
	for i := range parts {
		parts[i] = fmt.Sprintf("%02X", byte(addr>>(8*(5-i))))
	}
	return Device{Name: name, Address: strings.Join(parts[:], ":"), addr: addr}
}

// Find returns the paired printer with the given name or address, if any.
func Find(want string) (Device, bool, error) {
	devices, err := Paired()
	if err != nil {
		return Device{}, false, err
	}
	d, ok := match(devices, want)
	return d, ok, nil
}

func match(devices []Device, want string) (Device, bool) {
	for _, d := range devices {
		if strings.EqualFold(d.Name, want) || strings.EqualFold(d.Address, want) {
			return d, true
		}
	}
	return Device{}, false
}
