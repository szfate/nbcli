package classic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/szfate/nbcli/internal/b2pro"
)

var (
	bluetoothAPIs   = windows.NewLazySystemDLL("bluetoothapis.dll")
	findFirstDevice = bluetoothAPIs.NewProc("BluetoothFindFirstDevice")
	findNextDevice  = bluetoothAPIs.NewProc("BluetoothFindNextDevice")
	findDeviceClose = bluetoothAPIs.NewProc("BluetoothFindDeviceClose")
)

// searchParams is BLUETOOTH_DEVICE_SEARCH_PARAMS.
type searchParams struct {
	size              uint32
	authenticated     int32
	remembered        int32
	unknown           int32
	connected         int32
	issueInquiry      int32
	timeoutMultiplier uint8
	radio             windows.Handle
}

// deviceInfo is BLUETOOTH_DEVICE_INFO.
type deviceInfo struct {
	size          uint32
	_             uint32
	address       uint64
	class         uint32
	connected     int32
	remembered    int32
	authenticated int32
	lastSeen      windows.Systemtime
	lastUsed      windows.Systemtime
	name          [248]uint16
}

// Paired lists the B2 Pro printers paired with this computer.
func Paired() ([]Device, error) {
	out := []Device{}
	if err := findFirstDevice.Find(); err != nil {
		return out, nil // This Windows has no Bluetooth support.
	}
	params := searchParams{authenticated: 1, remembered: 1}
	params.size = uint32(unsafe.Sizeof(params))
	var info deviceInfo
	info.size = uint32(unsafe.Sizeof(info))
	h, _, err := findFirstDevice.Call(uintptr(unsafe.Pointer(&params)), uintptr(unsafe.Pointer(&info)))
	if h == 0 {
		// Reported when nothing is paired or there is no Bluetooth adapter.
		if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) || errors.Is(err, windows.ERROR_NOT_FOUND) {
			return out, nil
		}
		return nil, fmt.Errorf("list paired printers: %w", err)
	}
	defer findDeviceClose.Call(h)
	for {
		if name := windows.UTF16ToString(info.name[:]); strings.HasPrefix(name, namePrefix) {
			out = append(out, newDevice(name, info.address))
		}
		if ok, _, _ := findNextDevice.Call(h, uintptr(unsafe.Pointer(&info))); ok == 0 {
			return out, nil
		}
	}
}

var startWinsock = sync.OnceValue(func() error {
	var data windows.WSAData
	return windows.WSAStartup(0x0202, &data)
})

type conn struct {
	socket windows.Handle
	up     atomic.Bool
	close  func() error
}

// Connect opens a connection to a paired printer. It gives up when ctx ends.
func Connect(ctx context.Context, d Device) (b2pro.Transport, error) {
	if err := startWinsock(); err != nil {
		return nil, fmt.Errorf("start Windows networking: %w", err)
	}
	s, err := windows.Socket(windows.AF_BTH, windows.SOCK_STREAM, windows.BTHPROTO_RFCOMM)
	if err != nil {
		return nil, fmt.Errorf("cannot use Bluetooth: %w", err)
	}
	closeSocket := sync.OnceValue(func() error { return windows.Closesocket(s) })
	// Closing the socket makes a waiting connect return.
	stop := context.AfterFunc(ctx, func() { _ = closeSocket() })
	err = windows.Connect(s, &windows.SockaddrBth{BtAddr: d.addr, Port: channel})
	if !stop() {
		_ = closeSocket()
		return nil, ctx.Err()
	}
	if err != nil {
		_ = closeSocket()
		return nil, fmt.Errorf("connect to %s (check that it is on, in range and not in use by its own app): %w", d.Name, err)
	}
	c := &conn{socket: s, close: closeSocket}
	c.up.Store(true)
	return c, nil
}

func (c *conn) Listen(f func([]byte)) error {
	go func() {
		b := make([]byte, 1024)
		for {
			buf := windows.WSABuf{Len: uint32(len(b)), Buf: &b[0]}
			var n, flags uint32
			err := windows.WSARecv(c.socket, &buf, 1, &n, &flags, nil, nil)
			if err != nil || n == 0 {
				c.up.Store(false)
				return
			}
			f(append([]byte(nil), b[:n]...))
		}
	}()
	return nil
}

func (c *conn) Write(b []byte) error {
	for len(b) > 0 {
		buf := windows.WSABuf{Len: uint32(len(b)), Buf: &b[0]}
		var n uint32
		if err := windows.WSASend(c.socket, &buf, 1, &n, 0, nil, nil); err != nil {
			c.up.Store(false)
			return fmt.Errorf("send to printer: %w", err)
		}
		b = b[n:]
	}
	return nil
}

func (c *conn) Connected() bool { return c.up.Load() }

func (c *conn) Close() error {
	c.up.Store(false)
	return c.close() // Also ends the receive loop.
}
