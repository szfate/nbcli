// Package ble finds label printers over Bluetooth Low Energy and exposes a
// connection as a b2pro.Transport.
package ble

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"tinygo.org/x/bluetooth"
)

const (
	serviceUUID        = "e7810a71-73ae-499d-8c15-faa9aef0c3f2"
	characteristicUUID = "bef8d6c9-9c21-4c9e-b632-bd58c1009f9f"
	namePrefix         = "B2 Pro"

	scanTime = 5 * time.Second
	// Printers advertise irregularly, so allow longer when waiting for one.
	findTime = 15 * time.Second
)

// Device is a printer seen while scanning. Address is a MAC address, except on
// macOS, where the system substitutes its own identifier.
type Device struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	RSSI    int16  `json:"rssi"`

	addr bluetooth.Address
}

func (d Device) matches(want string) bool {
	return strings.EqualFold(d.Name, want) || strings.EqualFold(d.Address, want)
}

var enable = sync.OnceValue(func() error { return bluetooth.DefaultAdapter.Enable() })

// Scan lists B2 Pro printers in range. If want is set, the scan ends as soon as
// the printer with that name or address appears.
func Scan(ctx context.Context, want string) ([]Device, error) {
	if err := enable(); err != nil {
		return nil, fmt.Errorf("cannot use Bluetooth (is it switched on and permitted?): %w", err)
	}
	limit := scanTime
	if want != "" {
		limit = findTime
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	adapter := bluetooth.DefaultAdapter
	var mu sync.Mutex
	found := map[string]Device{}
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		close(started)
		done <- adapter.Scan(func(_ *bluetooth.Adapter, r bluetooth.ScanResult) {
			d := Device{Name: r.LocalName(), Address: r.Address.String(), RSSI: r.RSSI, addr: r.Address}
			if !strings.HasPrefix(d.Name, namePrefix) {
				return
			}
			mu.Lock()
			found[d.Address] = d
			mu.Unlock()
			if want != "" && d.matches(want) {
				cancel()
			}
		})
	}()
	<-started

	var scanErr error
	select {
	case scanErr = <-done:
	case <-ctx.Done():
		_ = adapter.StopScan()
		select {
		case scanErr = <-done:
		case <-time.After(2 * time.Second):
			scanErr = errors.New("the Bluetooth scan did not stop")
		}
	}
	if scanErr != nil {
		return nil, fmt.Errorf("scan: %w", scanErr)
	}

	mu.Lock()
	defer mu.Unlock()
	out := make([]Device, 0, len(found))
	for _, d := range found {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RSSI > out[j].RSSI })
	return out, nil
}

// Find returns the printer with the given name or address. The caller must name
// one: a scan can miss printers, so "the only one in range" may be a neighbour's.
func Find(ctx context.Context, want string) (Device, error) {
	if want == "" {
		return Device{}, errors.New("no printer chosen")
	}
	devices, err := Scan(ctx, want)
	if err != nil {
		return Device{}, err
	}
	if err := ctx.Err(); err != nil {
		return Device{}, err
	}
	for _, d := range devices {
		if d.matches(want) {
			return d, nil
		}
	}
	return Device{}, fmt.Errorf("printer %q not found: check that it is on, in range and not connected to the phone app", want)
}

// Conn is an open connection to a printer.
type Conn struct {
	device bluetooth.Device
	char   bluetooth.DeviceCharacteristic
}

// Connect opens a connection to a scanned device.
func Connect(d Device) (*Conn, error) {
	dev, err := bluetooth.DefaultAdapter.Connect(d.addr, bluetooth.ConnectionParams{})
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", d.Name, err)
	}
	char, err := findCharacteristic(dev)
	if err != nil {
		_ = dev.Disconnect()
		return nil, fmt.Errorf("connect to %s: %w", d.Name, err)
	}
	return &Conn{device: dev, char: char}, nil
}

func findCharacteristic(dev bluetooth.Device) (bluetooth.DeviceCharacteristic, error) {
	var none bluetooth.DeviceCharacteristic
	svcID, err := bluetooth.ParseUUID(serviceUUID)
	if err != nil {
		return none, err
	}
	charID, err := bluetooth.ParseUUID(characteristicUUID)
	if err != nil {
		return none, err
	}
	services, err := dev.DiscoverServices([]bluetooth.UUID{svcID})
	if err != nil {
		return none, fmt.Errorf("find printer service: %w", err)
	}
	if len(services) == 0 {
		return none, errors.New("printer service not found")
	}
	chars, err := services[0].DiscoverCharacteristics([]bluetooth.UUID{charID})
	if err != nil {
		return none, fmt.Errorf("find printer channel: %w", err)
	}
	if len(chars) == 0 {
		return none, errors.New("printer channel not found")
	}
	return chars[0], nil
}

// Listen implements b2pro.Transport.
func (c *Conn) Listen(f func([]byte)) error { return c.char.EnableNotifications(f) }

// Write implements b2pro.Transport.
func (c *Conn) Write(b []byte) error {
	if _, err := c.char.WriteWithoutResponse(b); err != nil {
		return fmt.Errorf("send to printer: %w", err)
	}
	return nil
}

// Connected implements b2pro.Transport.
func (c *Conn) Connected() bool {
	up, err := c.device.Connected()
	return err == nil && up
}

// Close implements b2pro.Transport.
func (c *Conn) Close() error { return c.device.Disconnect() }
