package tsubasa

import (
	"bytes"
	"context"
	"fmt"
	"github.com/AFK-in-RL/tsubasa/crypto"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/tsubasa/sizing"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// Opt-in scale fixture: 500 independent registered keys in 10 UDP listeners,
// 150 simultaneously authenticated TCP echo streams. Localhost only.
func TestTenShards150Online(t *testing.T) {
	if os.Getenv("TSUBASA_SCALE_TEST") != "1" {
		t.Skip("opt-in 150-client integration")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	echo, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer echo.Close()
	go func() {
		for {
			c, e := echo.Accept()
			if e != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
	const shards = 10
	const members = 50
	const online = 15
	runs := make([]*Runtime, shards)
	all := make([][]Peer, shards)
	for j := 0; j < shards; j++ {
		p := make([]Peer, members)
		for i := range p {
			id := j*members + i + 1
			p[i] = Peer{UID: id, Password: fmt.Sprintf("%s-%04d", strings.Repeat("fixture-key-", 4), id)}
		}
		r := New(Options{Address: "127.0.0.1:0"})
		r.dial = func(ctx context.Context, n, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, n, echo.Addr().String())
		}
		if e = r.Apply(p); e != nil {
			t.Fatal(e)
		}
		defer r.Close()
		runs[j] = r
		all[j] = p
		t.Logf("shard %d prepared with 50 Argon2id credentials", j+1)
	}
	ctx, deadlineCancel := context.WithTimeout(ctx, 4*time.Minute)
	defer deadlineCancel()
	// Derive client keys serially outside the connection stage (clients on
	// real devices compute these separately rather than one process KDF lock).
	clientKeys := make(map[int][]byte)
	for j := 0; j < shards; j++ {
		passwords := make([]string, online)
		for i := 0; i < online; i++ {
			passwords[i] = all[j][i].Password
		}
		for i, key := range crypto.DerivePSKs(passwords...) {
			clientKeys[all[j][i].UID] = key
		}
	}
	t.Log("150 client credentials derived independently; starting simultaneous connections")
	ready := make(chan error, shards*online)
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	var wg sync.WaitGroup
	for j, r := range runs {
		addr, e := net.ResolveUDPAddr("udp", r.Address())
		if e != nil {
			t.Fatal(e)
		}
		for i := 0; i < online; i++ {
			p := all[j][i]
			wg.Add(1)
			go func() {
				defer wg.Done()
				local, e := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
				if e != nil {
					ready <- e
					return
				}
				defer local.Close()
				cctx, ccancel := context.WithCancel(ctx)
				defer ccancel()
				cli := relay.NewClient(local, addr, relay.Config{PSK: clientKeys[p.UID], Win: sizing.Window{}, MaxWire: 1452, Policy: sizing.Auto}, time.Second)
				if e = cli.Start(cctx); e != nil {
					ready <- fmt.Errorf("uid %d auth: %w", p.UID, e)
					return
				}
				defer func() { ccancel(); cli.Wait() }()
				s, e := cli.OpenStream(echo.Addr().String())
				if e != nil {
					ready <- e
					return
				}
				defer s.Close()
				_ = s.SetDeadline(time.Now().Add(30 * time.Second))
				msg := bytes.Repeat([]byte{byte(p.UID % 251)}, 64)
				if _, e = s.Write(msg); e != nil {
					ready <- e
					return
				}
				buf := make([]byte, len(msg))
				if _, e = io.ReadFull(s, buf); e != nil || !bytes.Equal(buf, msg) {
					ready <- fmt.Errorf("uid %d echo: %v", p.UID, e)
					return
				}
				ready <- nil
				select {
				case <-release:
				case <-ctx.Done():
				}
			}()
		}
	}
	fails := 0
	for i := 0; i < shards*online; i++ {
		select {
		case e := <-ready:
			if e != nil {
				t.Log(e)
				fails++
			}
		case <-ctx.Done():
			close(release)
			wg.Wait()
			t.Fatal("scale timeout")
		}
	}
	if fails > 0 {
		close(release)
		wg.Wait()
		t.Fatalf("%d clients failed", fails)
	}
	total := 0
	for j, r := range runs {
		m := r.Online()
		total += len(m)
		if len(m) != online {
			t.Errorf("shard %d online %d", j, len(m))
		}
		tr := r.Snapshot()
		if len(tr) != online {
			t.Errorf("shard %d counter entries %d", j, len(tr))
		}
		for _, x := range tr {
			if x.Upload != 64 || x.Download != 64 {
				t.Errorf("uid %d traffic %+v", x.UID, x)
			}
		}
	}
	close(release)
	wg.Wait()
	if total != shards*online {
		t.Fatalf("active %d", total)
	}
	t.Logf("500 keys on 10 independent UDP listeners; %d simultaneous real TCP streams; all 64/64 bytes each", total)
}
