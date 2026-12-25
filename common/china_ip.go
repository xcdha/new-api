package common

import (
	"encoding/binary"
	"net"
	"net/netip"
	"sort"
	"strings"
	"sync"
)

// ipv6TrieNode is a compact binary trie for mainland China IPv6 prefixes.
type ipv6TrieNode struct {
	children [2]*ipv6TrieNode
	match    bool
}

var (
	chinaIPOnce   sync.Once
	chinaIPv6Trie *ipv6TrieNode
)

func initChinaIPData() {
	chinaIPOnce.Do(func() {
		root := &ipv6TrieNode{}
		for _, cidr := range chinaIPv6CIDRs {
			prefix, err := netip.ParsePrefix(cidr)
			if err != nil || !prefix.Addr().Is6() {
				continue
			}
			raw := prefix.Addr().As16()
			node := root
			for i := 0; i < prefix.Bits(); i++ {
				bit := (raw[i/8] >> uint(7-i%8)) & 1
				if node.children[bit] == nil {
					node.children[bit] = &ipv6TrieNode{}
				}
				node = node.children[bit]
			}
			node.match = true
		}
		chinaIPv6Trie = root
	})
}

func isChinaIPv4(value uint32) bool {
	index := sort.Search(len(chinaIPv4Ranges), func(i int) bool {
		return chinaIPv4Ranges[i][1] >= value
	})
	return index < len(chinaIPv4Ranges) && chinaIPv4Ranges[index][0] <= value
}

// IsChinaIP reports whether the given IP belongs to a mainland China allocation.
// The lookup is completely local and does not depend on a third-party API.
func IsChinaIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		return isChinaIPv4(binary.BigEndian.Uint32(v4))
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	if addr.Is4In6() {
		unmapped := addr.Unmap()
		raw := unmapped.As4()
		return isChinaIPv4(binary.BigEndian.Uint32(raw[:]))
	}
	if !addr.Is6() {
		return false
	}

	initChinaIPData()
	node := chinaIPv6Trie
	raw := addr.As16()
	for i := 0; i < 128; i++ {
		if node == nil {
			return false
		}
		bit := (raw[i/8] >> uint(7-i%8)) & 1
		node = node.children[bit]
		if node != nil && node.match {
			return true
		}
	}
	return node != nil && node.match
}

// IsChinaIPString parses an IP string without doing DNS resolution and checks
// whether it belongs to mainland China.
func IsChinaIPString(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	if addr, err := netip.ParseAddr(value); err == nil {
		return IsChinaIP(net.IP(addr.AsSlice()))
	}
	return IsChinaIP(net.ParseIP(value))
}

// IsNonPublicIP reports loopback, private, link-local, multicast and CGNAT
// addresses. These should never trigger the mainland China frontend block.
func IsNonPublicIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		// 100.64.0.0/10 carrier-grade NAT.
		if v4[0] == 100 && v4[1]&0xc0 == 64 {
			return true
		}
	}
	return false
}
