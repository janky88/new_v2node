package tsubasa

import (
	"bytes"
	"context"
	"errors"
	"github.com/AFK-in-RL/tsubasa/crypto"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/tsubasa/sizing"
	"github.com/AFK-in-RL/tsubasa/subscribe"
	panel "github.com/wyx2685/v2node/api/v2board"
	"github.com/wyx2685/v2node/conf"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCapacityEmptyAndTargetPolicy(t *testing.T) {
	r := New(Options{Address: "127.0.0.1:0"})
	defer r.Close()
	p := make([]Peer, Capacity+1)
	for i := range p {
		p[i] = Peer{UID: i + 1, Password: strings.Repeat("x", 32) + string(rune(i+65))}
	}
	if r.Apply(p) == nil {
		t.Fatal("accepted >50")
	}
	if err := r.Apply(nil); err != nil || r.Address() != "" {
		t.Fatal("empty snapshot listened", err)
	}
	if r.Apply([]Peer{p[0], p[0]}) == nil {
		t.Fatal("duplicate allowed")
	}
	for _, ip := range []string{"127.0.0.1", "10.0.0.1", "::1", "169.254.169.254", "::ffff:127.0.0.1", "100.64.1.1"} {
		if publicTarget(netip.MustParseAddr(ip)) {
			t.Fatal("private IP accepted", ip)
		}
	}
	if !publicTarget(netip.MustParseAddr("1.1.1.1")) {
		t.Fatal("public address rejected")
	}
}
func TestOutboxRetry(t *testing.T) {
	r := New(Options{})
	r.add(1, 100, 50)
	r.add(2, 20, 30)
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(dir, "pending.json")
	o, e := NewOutbox(path)
	if e != nil {
		t.Fatal(e)
	}
	var first Batch
	if o.Flush(r, func(b Batch) error { first = b; return errors.New("fail") }) == nil {
		t.Fatal("did not fail")
	}
	if len(r.Snapshot()) != 0 {
		t.Fatal("not moved to disk")
	}
	o, e = NewOutbox(path)
	if e != nil {
		t.Fatal(e)
	}
	r.add(1, 3, 4)
	calls := 0
	if e = o.Flush(r, func(b Batch) error {
		calls++
		if calls == 1 && (b.ID != first.ID || len(b.Traffic) != 2) {
			t.Fatal("lost pending batch")
		}
		if calls == 2 && (b.ID == first.ID || b.Traffic[0].Upload != 3) {
			t.Fatal("new batch mismatch")
		}
		return nil
	}); e != nil || calls != 2 {
		t.Fatal(e, calls)
	}
}
func TestRealTCPUDPAndRevocation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tcp, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer tcp.Close()
	go func() {
		for {
			c, e := tcp.Accept()
			if e != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	udp, e := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	defer udp.Close()
	go func() {
		buf := make([]byte, 65535)
		for {
			n, a, e := udp.ReadFromUDP(buf)
			if e != nil {
				return
			}
			udp.WriteToUDP(buf[:n], a)
		}
	}()
	r := New(Options{Address: "127.0.0.1:0"})
	defer r.Close()
	r.dial = func(ctx context.Context, n, a string) (net.Conn, error) {
		var d net.Dialer
		if n == "tcp" {
			return d.DialContext(ctx, n, tcp.Addr().String())
		}
		return d.DialContext(ctx, n, udp.LocalAddr().String())
	}
	peers := []Peer{{UID: 11, Password: strings.Repeat("a", 32)}, {UID: 22, Password: strings.Repeat("b", 32)}}
	// Optional actual PHP/Laravel HTTPS fixture. Test-only local TCP/UDP
	// targets stay pinned by the injected dialer, not accessible in production.
	var api *panel.Client
	if endpoint := os.Getenv("TSUBASA_FIXTURE_URL"); endpoint != "" {
		u, err := url.Parse(endpoint)
		if err != nil || u.Scheme != "https" || u.Hostname() != "127.0.0.1" {
			t.Fatal("fixture HTTPS loopback required")
		}
		api, err = panel.New(&conf.NodeConfig{Tsubasa: true, APIHost: endpoint, NodeID: 1, Key: strings.Repeat("a", 64)})
		if err != nil {
			t.Fatal(err)
		}
		n, err := api.GetNodeInfo(ctx)
		if err != nil || n == nil || n.Type != "tsubasa" {
			t.Fatal("actual PHP config", n, err)
		}
		users, err := api.GetUserList(ctx)
		if err != nil || len(users) != 2 {
			t.Fatal("actual PHP user API", len(users), err)
		}
		peers = nil
		for i, user := range users {
			peers = append(peers, Peer{UID: user.Id, Password: user.TsubasaPassword, SpeedLimit: user.SpeedLimit, DeviceLimit: user.DeviceLimit})
			sub, err := subscribe.Fetch(ctx, endpoint+"/api/v1/client/tsubasa?token="+strings.Repeat(string(rune('1'+i)), 32))
			if err != nil || len(sub) != 1 || sub[0].Password != user.TsubasaPassword || sub[0].Transport != "udp" {
				t.Fatal("actual dedicated PHP subscription mismatch", err)
			}
		}
		if unchanged, err := api.GetUserList(ctx); err != nil || unchanged != nil {
			t.Fatal("actual 304 ETag contract", err)
		}
		t.Log("actual HTTPS PHP config, independent user credentials, dedicated upstream subscription parsed, ETag 304")
	}
	if e = r.Apply(peers); e != nil {
		t.Fatal(e)
	}
	addr, e := net.ResolveUDPAddr("udp", r.Address())
	if e != nil {
		t.Fatal(e)
	}
	for i, p := range peers {
		local, e := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if e != nil {
			t.Fatal(e)
		}
		cctx, ccancel := context.WithTimeout(ctx, 20*time.Second)
		cli := relay.NewClient(local, addr, relay.Config{PSK: crypto.DerivePSK(p.Password), Win: sizing.Window{}, MaxWire: 1452, Policy: sizing.Auto}, time.Second)
		if e = cli.Start(cctx); e != nil {
			ccancel()
			local.Close()
			t.Fatal(e)
		}
		s, e := cli.OpenStream(tcp.Addr().String())
		if e != nil {
			t.Fatal(e)
		}
		s.SetDeadline(time.Now().Add(5 * time.Second))
		msg := bytes.Repeat([]byte{byte(i + 5)}, 100+i)
		if _, e = s.Write(msg); e != nil {
			t.Fatal(e)
		}
		buf := make([]byte, len(msg))
		if _, e = io.ReadFull(s, buf); e != nil || !bytes.Equal(buf, msg) {
			t.Fatal("TCP echo", e)
		}
		s.Close()
		u, e := cli.OpenUDP(udp.LocalAddr().String())
		if e != nil {
			t.Fatal(e)
		}
		u.SetReadDeadline(time.Now().Add(5 * time.Second))
		d := bytes.Repeat([]byte{byte(i + 9)}, 20+i)
		if e = u.SendDatagram(d); e != nil {
			t.Fatal(e)
		}
		got, e := u.ReadDatagram()
		if e != nil || !bytes.Equal(got, d) {
			t.Fatal("UDP echo", e)
		}
		u.Close()
		ccancel()
		cli.Wait()
		local.Close()
	}
	got := map[int]Traffic{}
	for _, tr := range r.Snapshot() {
		got[tr.UID] = tr
	}
	for i, p := range peers {
		n := int64(120 + 2*i)
		if got[p.UID].Upload != n || got[p.UID].Download != n {
			t.Fatalf("bad accounting uid %d: %+v", p.UID, got[p.UID])
		}
	}
	if api != nil {
		dir := t.TempDir()
		if e := os.Chmod(dir, 0700); e != nil {
			t.Fatal(e)
		}
		path := filepath.Join(dir, "pending.json")
		o, e := NewOutbox(path)
		if e != nil {
			t.Fatal(e)
		}
		convert := func(b Batch) []panel.UserTraffic {
			var out []panel.UserTraffic
			for _, x := range b.Traffic {
				out = append(out, panel.UserTraffic{UID: x.UID, Upload: x.Upload, Download: x.Download})
			}
			return out
		}
		var id string
		if e = o.Flush(r, func(b Batch) error {
			id = b.ID
			if e := api.ReportTsubasaTraffic(ctx, b.ID, convert(b)); e != nil {
				t.Fatal("actual PHP first ACK", e)
			}
			return errors.New("fixture simulated lost acknowledgement after actual DB commit")
		}); e == nil {
			t.Fatal("fixture should retain batch")
		}
		o, e = NewOutbox(path)
		if e != nil {
			t.Fatal(e)
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if e = o.Flush(r, func(b Batch) error {
			if b.ID != id {
				t.Fatal("batch ID changed")
			}
			return api.ReportTsubasaTraffic(canceled, b.ID, convert(b))
		}); e == nil {
			t.Fatal("canceled HTTP unexpectedly acknowledged")
		}
		if e = o.Flush(r, func(b Batch) error {
			if b.ID != id {
				t.Fatal("batch ID changed after failure")
			}
			return api.ReportTsubasaTraffic(ctx, b.ID, convert(b))
		}); e != nil {
			t.Fatal("actual PHP retry", e)
		}
		if e = api.ReportTsubasaOnline(ctx, map[int]int{}); e != nil {
			t.Fatal("actual PHP online snapshot", e)
		}
		t.Log("real upstream TCP+UDP two UIDs, actual PHP ACK, canceled retry retained, same batch retried exactly")
	}
	// Reconfigure a fixed port and prove removed credentials fail while the remaining user can authenticate.
	r.opt.Address = addr.String()
	if e = r.Apply(peers[1:]); e != nil {
		t.Fatal(e)
	}
	for i, p := range peers {
		local, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		cctx, ccancel := context.WithTimeout(ctx, 3*time.Second)
		cli := relay.NewClient(local, addr, relay.Config{PSK: crypto.DerivePSK(p.Password), MaxWire: 1452, Policy: sizing.Auto}, time.Second)
		err = cli.Start(cctx)
		if i == 0 && err == nil {
			ccancel()
			cli.Wait()
			local.Close()
			t.Fatal("revoked credential accepted")
		}
		if i == 1 && err != nil {
			ccancel()
			local.Close()
			t.Fatal("remaining user could not connect", err)
		}
		ccancel()
		if err == nil {
			cli.Wait()
		}
		local.Close()
	}
	if e = r.Apply(nil); e != nil || r.Address() != "" {
		t.Fatal("revocation did not close listener", e)
	}
}
