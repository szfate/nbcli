package classic

import (
	"testing"
	"unsafe"
)

// Windows rejects calls whose structures have the wrong size.
func TestStructureSizes(t *testing.T) {
	if n := unsafe.Sizeof(deviceInfo{}); n != 560 {
		t.Errorf("BLUETOOTH_DEVICE_INFO is %d bytes, want 560", n)
	}
	if n, want := unsafe.Sizeof(searchParams{}), 24+2*unsafe.Sizeof(uintptr(0)); n != want {
		t.Errorf("BLUETOOTH_DEVICE_SEARCH_PARAMS is %d bytes, want %d", n, want)
	}
}
