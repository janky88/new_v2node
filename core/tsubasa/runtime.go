// SPDX-License-Identifier: MPL-2.0
package tsubasa

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/AFK-in-RL/tsubasa/crypto"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/juju/ratelimit"
)

const Capacity = 50 // retain headroom below the upstream 64-key bound
type Peer struct {
	UID                     int
	Password                string
	SpeedLimit, DeviceLimit int
}
type Traffic struct {
	UID      int   `json:"uid"`
	Upload   int64 `json:"upload"`
	Download int64 `json:"download"`
}
type Options struct {
	Address        string
	Blocks         *BlockList
	MTU            int
	Window, Policy string
	Idle           time.Duration
	DialTimeout    time.Duration
}
type cachedKey struct {
	password string
	psk      []byte
}
type account struct {
	Peer
	bucket *ratelimit.Bucket
	ips    map[string]int
}
type Runtime struct {
	opt     Options
	applyMu sync.Mutex
	mu      sync.Mutex
	peers   map[int]*account
	keys    map[int]cachedKey        // protected by applyMu, current credentials only
	derive  func(...string) [][]byte // test instrumentation; defaults to upstream Argon2id
	active  map[*countConn]struct{}
	traffic map[int]Traffic
	cancel  context.CancelFunc
	done    chan error
	sock    *net.UDPConn
	dial    func(context.Context, string, string) (net.Conn, error) // private test injection only
}

func New(opt Options) *Runtime {
	if opt.MTU == 0 {
		opt.MTU = 1452
	}
	if opt.Window == "" {
		opt.Window = "auto"
	}
	if opt.Policy == "" {
		opt.Policy = "auto"
	}
	if opt.DialTimeout <= 0 {
		opt.DialTimeout = 10 * time.Second
	}
	return &Runtime{opt: opt, peers: make(map[int]*account), active: make(map[*countConn]struct{}), traffic: make(map[int]Traffic), keys: make(map[int]cachedKey), derive: crypto.DerivePSKs}
}
func (r *Runtime) config(peers []Peer) (relay.Config, error) {
	if len(peers) > Capacity {
		return relay.Config{}, fmt.Errorf("tsubasa: %d users exceeds shard capacity %d", len(peers), Capacity)
	}
	win, err := relay.ParseWindowIPTotal(r.opt.Window)
	if err != nil {
		return relay.Config{}, err
	}
	pol, err := relay.ParsePolicy(r.opt.Policy)
	if err != nil {
		return relay.Config{}, err
	}
	cfg := relay.Config{Win: win, Policy: pol, MaxWire: r.opt.MTU, Idle: r.opt.Idle, Transport: "udp", Streams: true, Dial: r.open}
	seenUID := map[int]bool{}
	seenKey := map[string]bool{}
	keys := make(map[int]cachedKey, len(peers))
	var missing []Peer
	var passwords []string
	for _, p := range peers {
		if p.UID <= 0 || len(p.Password) < 32 || len(p.Password) > 256 || p.SpeedLimit < 0 || p.SpeedLimit > 100000 || p.DeviceLimit < 0 || seenUID[p.UID] || seenKey[p.Password] {
			return relay.Config{}, errors.New("tsubasa: invalid or duplicate peer credential/limits")
		}
		seenUID[p.UID] = true
		seenKey[p.Password] = true
		if k, ok := r.keys[p.UID]; ok && k.password == p.Password {
			keys[p.UID] = k
		} else {
			missing = append(missing, p)
			passwords = append(passwords, p.Password)
		}
	}
	// Do not repeat Argon2 for unchanged credentials every poll or limit
	// change. Batch-new keys using upstream's unchanged KDF and memory bound.
	for i, psk := range r.derive(passwords...) {
		p := missing[i]
		keys[p.UID] = cachedKey{password: p.Password, psk: psk}
	}
	for _, p := range peers {
		cfg.Peers = append(cfg.Peers, relay.Peer{Name: strconv.Itoa(p.UID), PSK: keys[p.UID].psk, StreamsOnly: true})
	}
	if len(peers) > 0 {
		err = cfg.Validate()
	}
	if err == nil {
		r.keys = keys
	}
	return cfg, err
}
func (r *Runtime) Apply(peers []Peer) error {
	r.applyMu.Lock()
	defer r.applyMu.Unlock()
	cfg, err := r.config(peers)
	if err != nil {
		return err
	}
	r.mu.Lock()
	same := len(peers) == len(r.peers)
	for _, p := range peers {
		if a := r.peers[p.UID]; a == nil || a.Peer != p {
			same = false
		}
	}
	running := r.done != nil
	if running {
		select {
		case <-r.done:
			running = false
			r.done = nil
		default:
		}
	}
	r.mu.Unlock()
	if same && (running || len(peers) == 0 && r.cancel == nil) {
		return nil
	}
	// Restart the shard only when its authorized snapshot changes. This avoids
	// retaining removed key indices indefinitely. Fail closed on empty snapshots.
	r.stop()
	if len(peers) == 0 {
		return nil
	}
	addr, err := net.ResolveUDPAddr("udp", r.opt.Address)
	if err != nil {
		return err
	}
	sock, err := net.ListenUDP("udp", addr)
	if err != nil {
		return err
	}
	srv, err := relay.NewStreamsOnlyServer(sock, cfg)
	if err != nil {
		sock.Close()
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	r.mu.Lock()
	for _, p := range peers {
		a := &account{Peer: p, ips: make(map[string]int)}
		if p.SpeedLimit > 0 {
			limit := int64(p.SpeedLimit) * 1000000 / 8
			a.bucket = ratelimit.NewBucketWithRate(float64(limit), limit)
		}
		r.peers[p.UID] = a
	}
	r.sock = sock
	r.cancel = cancel
	r.done = done
	r.mu.Unlock()
	go func() { e := srv.Run(ctx); done <- e; close(done) }()
	return nil
}
func (r *Runtime) stop() {
	r.mu.Lock()
	r.peers = make(map[int]*account)
	cancel, done, sock := r.cancel, r.done, r.sock
	r.cancel = nil
	r.done = nil
	r.sock = nil
	var active []*countConn
	for c := range r.active {
		active = append(active, c)
	}
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if sock != nil {
		sock.Close()
	}
	for _, c := range active {
		c.Close()
	}
	if done != nil {
		<-done
	}
}
func (r *Runtime) Close() {
	r.applyMu.Lock()
	defer r.applyMu.Unlock()
	r.stop()
	r.keys = make(map[int]cachedKey)
}

// NeedsRestart detects an unexpectedly ended listener even when the panel sends HTTP 304.
func (r *Runtime) NeedsRestart() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.peers) == 0 {
		return false
	}
	if r.done == nil {
		return true
	}
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}
func (r *Runtime) Address() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sock == nil {
		return ""
	}
	return r.sock.LocalAddr().String()
}
func publicTarget(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	// CGNAT, documentation, benchmarking and reserved destinations are not public egress.
	for _, p := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "2001:db8::/32", "64:ff9b::/96", "64:ff9b:1::/48", "2002::/16", "fec0::/10"} {
		if netip.MustParsePrefix(p).Contains(ip) {
			return false
		}
	}
	return true
}
func (r *Runtime) dialPublic(ctx context.Context, network, target string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(target)
	if err != nil {
		return nil, err
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return nil, errors.New("invalid destination port")
	}
	if r.opt.Blocks.HostBlocked(host, p) {
		return nil, errors.New("destination blocked by routing policy")
	}
	var ips []netip.Addr
	if ip, e := netip.ParseAddr(host); e == nil {
		ips = []netip.Addr{ip}
	} else {
		ips, err = net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
	}
	for _, ip := range ips {
		if !publicTarget(ip) || r.opt.Blocks.IPBlocked(ip) {
			return nil, errors.New("destination not public")
		}
	}
	d := net.Dialer{Timeout: r.opt.DialTimeout}
	var last error
	for _, ip := range ips {
		c, e := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if e == nil {
			return c, nil
		}
		last = e
	}
	if last == nil {
		last = errors.New("no allowed address")
	}
	return nil, last
}
func (r *Runtime) open(ctx context.Context, network, target string) (net.Conn, error) {
	if network != "tcp" && network != "udp" {
		return nil, errors.New("unsupported transport")
	}
	name, ok := relay.DialUser(ctx)
	if !ok {
		return nil, errors.New("peer required")
	}
	uid, err := strconv.Atoi(name)
	if err != nil {
		return nil, errors.New("invalid peer")
	}
	ip, ok := relay.DialPeerIP(ctx)
	if !ok || !ip.IsValid() {
		return nil, errors.New("peer IP unavailable")
	}
	ipstr := ip.String()
	r.mu.Lock()
	a := r.peers[uid]
	if a == nil {
		r.mu.Unlock()
		return nil, errors.New("peer revoked")
	}
	if a.DeviceLimit > 0 && a.ips[ipstr] == 0 && len(a.ips) >= a.DeviceLimit {
		r.mu.Unlock()
		return nil, errors.New("device limit")
	}
	a.ips[ipstr]++
	r.mu.Unlock()
	dial := r.dialPublic
	if r.dial != nil {
		dial = r.dial
	}
	conn, err := dial(ctx, network, target)
	if err != nil {
		r.release(a, ipstr)
		return nil, err
	}
	cc := &countConn{Conn: conn, r: r, a: a, ip: ipstr, network: network}
	r.mu.Lock()
	if r.peers[uid] != a {
		r.mu.Unlock()
		conn.Close()
		r.release(a, ipstr)
		return nil, errors.New("peer revoked during dial")
	}
	r.active[cc] = struct{}{}
	r.mu.Unlock()
	return cc, nil
}
func (r *Runtime) release(a *account, ip string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if a.ips[ip] <= 1 {
		delete(a.ips, ip)
	} else {
		a.ips[ip]--
	}
}
func (r *Runtime) add(uid int, u, d int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t := r.traffic[uid]
	t.UID = uid
	t.Upload += u
	t.Download += d
	r.traffic[uid] = t
}
func (r *Runtime) Snapshot() []Traffic {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Traffic, 0, len(r.traffic))
	for _, t := range r.traffic {
		if t.Upload != 0 || t.Download != 0 {
			out = append(out, t)
		}
	}
	return out
}
func (r *Runtime) Ack(batch []Traffic) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range batch {
		cur := r.traffic[t.UID]
		cur.Upload -= t.Upload
		cur.Download -= t.Download
		if cur.Upload == 0 && cur.Download == 0 {
			delete(r.traffic, t.UID)
		} else {
			r.traffic[t.UID] = cur
		}
	}
}
func (r *Runtime) Online() map[int][]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := make(map[int][]string)
	for id, a := range r.peers {
		for ip := range a.ips {
			m[id] = append(m[id], ip)
		}
	}
	return m
}

type countConn struct {
	net.Conn
	r           *Runtime
	a           *account
	ip, network string
	once        sync.Once
	ioMu        sync.RWMutex
	closed      bool
}

func (c *countConn) Read(b []byte) (int, error) {
	c.ioMu.RLock()
	defer c.ioMu.RUnlock()
	if c.closed {
		return 0, net.ErrClosed
	}
	n, e := c.Conn.Read(b)
	if n > 0 {
		c.r.add(c.a.UID, 0, int64(n))
		if c.a.bucket != nil {
			c.a.bucket.Wait(int64(n))
		}
	}
	return n, e
}
func (c *countConn) Write(b []byte) (int, error) {
	c.ioMu.RLock()
	defer c.ioMu.RUnlock()
	if c.closed {
		return 0, net.ErrClosed
	}
	if c.a.bucket != nil {
		c.a.bucket.Wait(int64(len(b)))
	}
	n, e := c.Conn.Write(b)
	if n > 0 {
		c.r.add(c.a.UID, int64(n), 0)
	}
	if e == nil && n != len(b) {
		return n, io.ErrShortWrite
	}
	return n, e
}
func (c *countConn) Close() error {
	e := c.Conn.Close()
	c.ioMu.Lock()
	c.closed = true
	c.ioMu.Unlock()
	c.once.Do(func() { c.r.mu.Lock(); delete(c.r.active, c); c.r.mu.Unlock(); c.r.release(c.a, c.ip) })
	return e
}
func (c *countConn) CloseWrite() error {
	if w, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return w.CloseWrite()
	}
	return c.Close()
}
