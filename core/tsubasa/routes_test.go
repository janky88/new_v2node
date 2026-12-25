package tsubasa

import (
	"context"
	"net/netip"
	"testing"
)

func TestBlockRulesFailClosed(t *testing.T) {
	b, e := CompileBlockRules([]BlockRule{{"block", []string{"domain:example.test", "full:exact.test", "regexp:^deny[0-9]"}}, {"block_ip", []string{"8.8.8.0/24", "2001:4860::/32"}}, {"block_port", []string{"25", "465-467"}}})
	if e != nil {
		t.Fatal(e)
	}
	if !b.HostBlocked("www.example.test.", 443) || b.HostBlocked("notexample.test", 443) || !b.HostBlocked("deny1.test", 443) || !b.HostBlocked("unrelated.test", 466) || !b.IPBlocked(netip.MustParseAddr("8.8.8.8")) || b.IPBlocked(netip.MustParseAddr("8.8.9.8")) {
		t.Fatal("route mismatch")
	}
	r := New(Options{Blocks: b})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, target := range []string{"www.example.test:443", "8.8.8.8:443", "8.8.9.8:25"} {
		c, e := r.dialPublic(ctx, "tcp", target)
		if c != nil {
			c.Close()
		}
		if e == nil || (e.Error() != "destination blocked by routing policy" && e.Error() != "destination not public") {
			t.Fatal("blocked target not rejected before dialing", e)
		}
	}
	for _, rule := range []BlockRule{{"block", []string{"geosite:cn"}}, {"route", []string{"example.test"}}, {"block_ip", []string{"geoip:cn"}}, {"block_port", []string{"99999"}}} {
		if _, e := CompileBlockRules([]BlockRule{rule}); e == nil {
			t.Fatal("unsupported accepted")
		}
	}
}
