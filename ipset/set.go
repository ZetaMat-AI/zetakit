// Package ipset matches IP addresses against individual addresses and CIDR networks.
package ipset

import (
	"errors"
	"net/netip"
	"strings"

	"github.com/ZetaMat-AI/zetakit/set"
)

// Set is empty by default. Finish adding entries before sharing it for reads.
type Set struct {
	exact    set.Set[netip.Addr]
	prefixes []netip.Prefix
}

// Add accepts an IP address or a CIDR starting at its network address.
func (s *Set) Add(entry string) error {
	prefix, err := parsePrefix(strings.TrimSpace(entry))
	if err != nil {
		return err
	}
	if prefix.IsSingleIP() {
		s.exact.Add(prefix.Addr())
		return nil
	}
	s.prefixes = append(s.prefixes, prefix)
	return nil
}

// Empty reports whether the set has no entries.
func (s Set) Empty() bool { return s.exact.Empty() && len(s.prefixes) == 0 }

// Contains treats IPv4-mapped addresses as IPv4 and ignores interface zones.
func (s Set) Contains(ip netip.Addr) bool {
	ip = ip.WithZone("").Unmap()
	if s.exact.Contains(ip) {
		return true
	}
	for _, prefix := range s.prefixes {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}

func parsePrefix(value string) (netip.Prefix, error) {
	if addr, err := netip.ParseAddr(value); err == nil && addr.Zone() == "" {
		addr = addr.Unmap()
		return netip.PrefixFrom(addr, addr.BitLen()), nil
	}
	prefix, err := netip.ParsePrefix(value)
	if err != nil {
		return netip.Prefix{}, errors.New("expected an IP address or CIDR")
	}
	if prefix != prefix.Masked() {
		return netip.Prefix{}, errors.New("CIDR must start at the network address")
	}
	if !prefix.Addr().Is4In6() {
		return prefix, nil
	}
	// IPv4-mapped IPv6 prefixes have 96 leading bits before the IPv4 address.
	const mappedBits = 96
	return netip.PrefixFrom(prefix.Addr().Unmap(), prefix.Bits()-mappedBits), nil
}
