// Package usb connects to a label printer over a USB cable, where it appears
// as a serial port, and exposes it as a b2pro.Transport.
package usb

import (
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"
)

const (
	vendorID = "3513" // NIIMBOT
	baudRate = 115200
)

// Port is a serial port that belongs to a label printer.
type Port struct {
	Name   string `json:"port"`
	Serial string `json:"serial,omitempty"`
}

// List returns the label printers connected by USB.
func List() ([]Port, error) {
	all, err := enumerator.GetDetailedPortsList()
	if err != nil {
		return nil, fmt.Errorf("list USB ports: %w", err)
	}
	return printers(all), nil
}

func printers(all []*enumerator.PortDetails) []Port {
	out := []Port{}
	for _, p := range all {
		if p.IsUSB && strings.EqualFold(p.VID, vendorID) {
			out = append(out, Port{Name: p.Name, Serial: p.SerialNumber})
		}
	}
	return out
}

// Find returns the only connected printer.
func Find() (Port, error) {
	ports, err := List()
	if err != nil {
		return Port{}, err
	}
	return only(ports)
}

func only(ports []Port) (Port, error) {
	switch len(ports) {
	case 0:
		return Port{}, errors.New("no printer found on USB: check the cable and that the printer is on")
	case 1:
		return ports[0], nil
	}
	return Port{}, errors.New("several printers found on USB: leave only one connected")
}

// Conn is an open connection to a printer.
type Conn struct {
	port serial.Port
	up   atomic.Bool
}

// Connect opens a port.
func Connect(p Port) (*Conn, error) {
	port, err := serial.Open(p.Name, &serial.Mode{BaudRate: baudRate})
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", p.Name, err)
	}
	return newConn(port), nil
}

func newConn(port serial.Port) *Conn {
	c := &Conn{port: port}
	c.up.Store(true)
	return c
}

// Listen implements b2pro.Transport.
func (c *Conn) Listen(f func([]byte)) error {
	// Without a timeout, Read could block past Close on some systems.
	if err := c.port.SetReadTimeout(200 * time.Millisecond); err != nil {
		return err
	}
	go func() {
		buf := make([]byte, 1024)
		for c.up.Load() {
			n, err := c.port.Read(buf)
			if err != nil {
				c.up.Store(false)
				return
			}
			if n > 0 {
				f(append([]byte(nil), buf[:n]...))
			}
		}
	}()
	return nil
}

// Write implements b2pro.Transport.
func (c *Conn) Write(b []byte) error {
	for len(b) > 0 {
		n, err := c.port.Write(b)
		if err != nil {
			c.up.Store(false)
			return fmt.Errorf("send to printer: %w", err)
		}
		b = b[n:]
	}
	return nil
}

// Connected implements b2pro.Transport.
func (c *Conn) Connected() bool { return c.up.Load() }

// Close implements b2pro.Transport.
func (c *Conn) Close() error {
	c.up.Store(false)
	return c.port.Close()
}
