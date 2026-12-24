package fetch

import (
	"net/netip"
	"testing"
)

func TestReservedRanges(t *testing.T) {
	for _, a := range []string{"::7f00:1", "::a00:1", "64:ff9b::a00:1", "64:ff9b:1::a00:1", "2002:7f00:1::", "2001:0:1::1", "fec0::1",
		"100::1", "3fff::1", "5f00::1", "192.0.2.1", "198.51.100.1", "203.0.113.1", "192.88.99.1"} {
		if Allowed(netip.MustParseAddr(a)) {
			t.Errorf("%s is allowed", a)
		}
	}
	for _, a := range []string{"8.8.8.8", "192.0.3.1", "203.0.114.1", "2001:4860:4860::8888", "2606:4700::1111", "2a00:1450::1", "2001:200::1"} {
		if !Allowed(netip.MustParseAddr(a)) {
			t.Errorf("%s is refused", a)
		}
	}
}
