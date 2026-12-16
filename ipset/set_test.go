package ipset_test

import (
	"net/netip"
	"testing"

	"github.com/ZetaMat-AI/zetakit/ipset"
)

func TestContains(t *testing.T) {
	var s ipset.Set
	for _, entry := range []string{"192.0.2.1", "::ffff:198.51.100.0/120", "2001:db8::/32", "fe80::1"} {
		if err := s.Add(entry); err != nil {
			t.Fatal(err)
		}
	}
	for _, addr := range []string{"::ffff:192.0.2.1", "198.51.100.255", "2001:db8::a", "fe80::1%en0"} {
		if !s.Contains(netip.MustParseAddr(addr)) {
			t.Errorf("missing address %s", addr)
		}
	}
	for _, addr := range []string{"192.0.2.2", "198.51.101.0", "2001:db9::1"} {
		if s.Contains(netip.MustParseAddr(addr)) {
			t.Errorf("unexpected match for %s", addr)
		}
	}
}

func TestInvalidEntry(t *testing.T) {
	var s ipset.Set
	for _, entry := range []string{"", "example.org", "192.0.2.1/24", "fe80::1%en0"} {
		if err := s.Add(entry); err == nil || !s.Empty() {
			t.Errorf("accepted invalid entry %q", entry)
		}
	}
}
