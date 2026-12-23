package classic

import "testing"

func TestMatchNeedsExactNameOrAddress(t *testing.T) {
	devices := []Device{newDevice("B2 Pro-A1", 0x0B0000000001), newDevice("B2 Pro-B2", 0x0B00000000FF)}
	for want, addr := range map[string]string{"B2 Pro-B2": "0B:00:00:00:00:FF", "b2 pro-a1": "0B:00:00:00:00:01", "0b:00:00:00:00:ff": "0B:00:00:00:00:FF"} {
		if d, ok := match(devices, want); !ok || d.Address != addr {
			t.Errorf("%q: got %+v, %v", want, d, ok)
		}
	}
	for _, want := range []string{"", "B2 Pro", "B2 Pro-C3"} {
		if d, ok := match(devices, want); ok {
			t.Errorf("%q matched %+v", want, d)
		}
	}
}
