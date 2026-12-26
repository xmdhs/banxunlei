package rules

import (
	"net/netip"
	"strconv"
	"strings"

	"github.com/gaissmai/bart"
)

// IPRuleEntry represents a single parsed CIDR/IP rule and its optional comment.
type IPRuleEntry struct {
	CIDR    string `json:"cidr"`
	Comment string `json:"comment,omitempty"`
}

// IPList is an immutable IPv4/IPv6 CIDR lookup table backed by bart.
type IPList struct {
	table   *bart.Table[string]
	entries []IPRuleEntry
	count   int
}

func NewEmptyIPList() *IPList {
	return &IPList{table: new(bart.Table[string])}
}

// ParseIPList parses BTN IP rule text (IPv4/IPv6 single IP, CIDR, # or // comments, inline # comments, and eMule DAT ranges).
func ParseIPList(data string) *IPList {
	tbl := new(bart.Table[string])
	var entries []IPRuleEntry
	count := 0
	var commentLines []string

	for _, rawLine := range strings.Split(data, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r"))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			commentLines = append(commentLines, strings.TrimSpace(line[1:]))
			continue
		}
		if strings.HasPrefix(line, "//") {
			commentLines = append(commentLines, strings.TrimSpace(line[2:]))
			continue
		}

		preComment := strings.Join(commentLines, "\n")
		commentLines = nil

		// eMule / DAT format: "start - end , level , comment" or "start , end , level , comment"
		if strings.Contains(line, ",") {
			parts := strings.Split(line, ",")
			var startStr, endStr, levelStr, commentStr string
			if len(parts) >= 3 && strings.Contains(parts[0], "-") {
				rangeParts := strings.SplitN(parts[0], "-", 2)
				startStr, endStr = rangeParts[0], rangeParts[1]
				levelStr = parts[1]
				commentStr = strings.Join(parts[2:], ",")
			} else if len(parts) >= 3 {
				startStr, endStr, levelStr = parts[0], parts[1], parts[2]
				if len(parts) > 3 {
					commentStr = strings.Join(parts[3:], ",")
				}
			} else {
				continue
			}
			level, err := strconv.Atoi(strings.TrimSpace(levelStr))
			if err != nil || level >= 128 {
				continue
			}
			start, err1 := parseLooseIP(startStr)
			end, err2 := parseLooseIP(endStr)
			if err1 != nil || err2 != nil {
				continue
			}
			comment := preComment
			if strings.TrimSpace(commentStr) != "" {
				comment = strings.TrimSpace(commentStr)
			}
			for _, pfx := range rangeToPrefixes(start, end) {
				tbl.Insert(pfx, comment)
				entries = append(entries, IPRuleEntry{CIDR: pfx.String(), Comment: comment})
				count++
			}
			continue
		}

		comment := preComment
		ipPart := line
		if idx := strings.Index(line, "#"); idx >= 0 {
			ipPart = strings.TrimSpace(line[:idx])
			if c := strings.TrimSpace(line[idx+1:]); c != "" {
				comment = c
			}
		} else if idx := strings.Index(line, "//"); idx >= 0 {
			ipPart = strings.TrimSpace(line[:idx])
			if c := strings.TrimSpace(line[idx+2:]); c != "" {
				comment = c
			}
		}

		if pfx, err := parseIPOrPrefix(ipPart); err == nil {
			tbl.Insert(pfx, comment)
			entries = append(entries, IPRuleEntry{CIDR: pfx.String(), Comment: comment})
			count++
		}
	}

	return &IPList{table: tbl, entries: entries, count: count}
}

func (l *IPList) Entries() []IPRuleEntry {
	if l == nil || len(l.entries) == 0 {
		return nil
	}
	return l.entries
}

func (l *IPList) Size() int {
	if l == nil {
		return 0
	}
	return l.count
}

func (l *IPList) Match(ipStr string) (string, bool) {
	if l == nil || l.table == nil || l.count == 0 {
		return "", false
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err != nil {
		return "", false
	}
	return l.table.Lookup(addr.Unmap())
}

func parseIPOrPrefix(s string) (netip.Prefix, error) {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return netip.Prefix{}, err
		}
		return p.Masked(), nil
	}
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	addr = addr.Unmap()
	return netip.PrefixFrom(addr, addr.BitLen()), nil
}

// parseLooseIP parses standard IPs as well as zero-padded IPv4 octets used in eMule DAT files (e.g. 016.000.000.000).
func parseLooseIP(s string) (netip.Addr, error) {
	s = strings.TrimSpace(s)
	if addr, err := netip.ParseAddr(s); err == nil {
		return addr.Unmap(), nil
	}
	parts := strings.Split(s, ".")
	if len(parts) == 4 {
		var b [4]byte
		for i, p := range parts {
			n, err := strconv.Atoi(strings.TrimSpace(p))
			if err != nil || n < 0 || n > 255 {
				return netip.Addr{}, strconv.ErrSyntax
			}
			b[i] = byte(n)
		}
		return netip.AddrFrom4(b), nil
	}
	return netip.ParseAddr(s)
}

func rangeToPrefixes(start, end netip.Addr) []netip.Prefix {
	start, end = start.Unmap(), end.Unmap()
	if start.BitLen() != end.BitLen() || start.Compare(end) > 0 {
		return nil
	}
	if start == end {
		return []netip.Prefix{netip.PrefixFrom(start, start.BitLen())}
	}
	if start.Is4() {
		s := ipv4ToUint32(start)
		e := ipv4ToUint32(end)
		var out []netip.Prefix
		for s <= e {
			bits := 32
			for bits > 0 {
				nextBits := bits - 1
				mask := ^uint32(0) << (32 - nextBits)
				if (s & ^mask) != 0 {
					break
				}
				endOfBlock := s | ^mask
				if endOfBlock > e {
					break
				}
				bits = nextBits
			}
			out = append(out, netip.PrefixFrom(uint32ToIPv4(s), bits))
			blockSize := uint64(1) << (32 - bits)
			if uint64(s)+blockSize > 0xFFFFFFFF {
				break
			}
			s += uint32(blockSize)
		}
		return out
	}
	// 只有完全落在区间内的前缀才能加入，跨边界时分别处理两半。
	var out []netip.Prefix
	var split func(netip.Prefix)
	split = func(p netip.Prefix) {
		lo := p.Addr()
		if lo.Compare(end) > 0 {
			return
		}
		hi := lo.As16()
		for i := p.Bits(); i < 128; i++ {
			hi[i/8] |= 1 << (7 - i%8)
		}
		last := netip.AddrFrom16(hi)
		if last.Compare(start) < 0 {
			return
		}
		if lo.Compare(start) >= 0 && last.Compare(end) <= 0 {
			out = append(out, p)
			return
		}
		n := p.Bits()
		split(netip.PrefixFrom(lo, n+1))
		right := lo.As16()
		right[n/8] |= 1 << (7 - n%8)
		split(netip.PrefixFrom(netip.AddrFrom16(right), n+1))
	}
	split(netip.PrefixFrom(netip.IPv6Unspecified(), 0))
	return out
}

func ipv4ToUint32(a netip.Addr) uint32 {
	b := a.As4()
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

func uint32ToIPv4(v uint32) netip.Addr {
	return netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)})
}
