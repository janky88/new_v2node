// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
package relay

import (
	"context"
	"errors"
	"net"
	"sync"
)

// NewStreamsOnlyServer accepts authenticated streams/datagrams without a TUN
// device or fixed UDP upstream. Every key must explicitly refuse inner packets.
func NewStreamsOnlyServer(conn *net.UDPConn, cfg Config) (*Server, error) {
	if conn == nil || cfg.Transport != "" && cfg.Transport != "udp" || !cfg.Streams || len(cfg.PSK) != 0 || len(cfg.Peers) == 0 || len(cfg.Peers) > MaxClients || cfg.Carried != nil || cfg.ClientToClient {
		return nil, errors.New("relay: streams-only server requires UDP, independent stream peers and no shared key")
	}
	for _, peer := range cfg.Peers {
		if !peer.StreamsOnly || peer.Name == "" || peer.Refuse != "" {
			return nil, errors.New("relay: every peer must have a named streams-only credential")
		}
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	s := NewServer(conn, nil, cfg)
	s.newUpstream = func(context.Context, uint32) (upConn, error) {
		return &noPacketUpstream{closed: make(chan struct{})}, nil
	}
	return s, nil
}

type noPacketUpstream struct {
	closed chan struct{}
	once   sync.Once
}

func (u *noPacketUpstream) WriteApp([]byte) error    { return errors.New("relay: inner packets disabled") }
func (u *noPacketUpstream) ReadApp() ([]byte, error) { <-u.closed; return nil, net.ErrClosed }
func (u *noPacketUpstream) Close() error             { u.once.Do(func() { close(u.closed) }); return nil }
