// SPDX-License-Identifier: MPL-2.0
package tsubasa

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

type BlockRule struct {
	Action string
	Match  []string
}
type domainRule struct {
	kind, value string
	re          *regexp.Regexp
}
type portRule struct{ lo, hi int }
type BlockList struct {
	domains []domainRule
	ips     []netip.Prefix
	ports   []portRule
}

func CompileBlockRules(rules []BlockRule) (*BlockList, error) {
	b := &BlockList{}
	for _, rule := range rules {
		if len(rule.Match) == 0 {
			return nil, errors.New("empty Tsubasa block rule")
		}
		for _, m := range rule.Match {
			if m == "" {
				return nil, errors.New("empty Tsubasa rule match")
			}
			switch rule.Action {
			case "block":
				kind, value := "plain", m
				if i := strings.IndexByte(m, ':'); i >= 0 {
					kind, value = m[:i], m[i+1:]
				}
				if value == "" {
					return nil, errors.New("empty domain rule")
				}
				d := domainRule{kind: kind, value: strings.ToLower(value)}
				switch kind {
				case "plain", "domain", "full":
				case "regexp":
					re, e := regexp.Compile(value)
					if e != nil {
						return nil, e
					}
					d.re = re
				default:
					return nil, fmt.Errorf("unsupported Tsubasa domain rule %s", kind)
				}
				b.domains = append(b.domains, d)
			case "block_ip":
				p, e := netip.ParsePrefix(m)
				if e != nil {
					ip, x := netip.ParseAddr(m)
					if x != nil {
						return nil, fmt.Errorf("invalid Tsubasa IP rule: %s", m)
					}
					ip = ip.Unmap()
					p = netip.PrefixFrom(ip, ip.BitLen())
				}
				if p.Addr().Is4In6() {
					return nil, errors.New("mapped IPv6 prefixes are unsupported")
				}
				b.ips = append(b.ips, p.Masked())
			case "block_port":
				for _, piece := range strings.Split(m, ",") {
					x := strings.Split(piece, "-")
					if len(x) > 2 {
						return nil, errors.New("invalid port range")
					}
					lo, e := strconv.Atoi(x[0])
					if e != nil || lo < 1 || lo > 65535 {
						return nil, errors.New("invalid port")
					}
					hi := lo
					if len(x) == 2 {
						hi, e = strconv.Atoi(x[1])
						if e != nil || hi < lo || hi > 65535 {
							return nil, errors.New("invalid port range")
						}
					}
					b.ports = append(b.ports, portRule{lo, hi})
				}
			default:
				return nil, fmt.Errorf("unsupported Tsubasa route action: %s", rule.Action)
			}
		}
	}
	return b, nil
}
func (b *BlockList) HostBlocked(host string, port int) bool {
	if b == nil {
		return false
	}
	for _, p := range b.ports {
		if port >= p.lo && port <= p.hi {
			return true
		}
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, d := range b.domains {
		switch d.kind {
		case "plain":
			if strings.Contains(host, d.value) {
				return true
			}
		case "full":
			if host == d.value {
				return true
			}
		case "domain":
			if host == d.value || strings.HasSuffix(host, "."+d.value) {
				return true
			}
		case "regexp":
			if d.re.MatchString(host) {
				return true
			}
		}
	}
	return false
}
func (b *BlockList) IPBlocked(ip netip.Addr) bool {
	if b == nil {
		return false
	}
	for _, p := range b.ips {
		if p.Contains(ip.Unmap()) {
			return true
		}
	}
	return false
}
