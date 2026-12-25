package tsubasa

import (
	"github.com/AFK-in-RL/tsubasa/crypto"
	"strings"
	"testing"
)

func TestKeyDerivationOnlyForChangedCredentials(t *testing.T) {
	r := New(Options{Address: "127.0.0.1:0"})
	defer r.Close()
	calls := 0
	r.derive = func(p ...string) [][]byte { calls += len(p); return crypto.DerivePSKs(p...) }
	a := Peer{UID: 1, Password: strings.Repeat("a", 32)}
	b := Peer{UID: 2, Password: strings.Repeat("b", 32)}
	if e := r.Apply([]Peer{a, b}); e != nil {
		t.Fatal(e)
	}
	if e := r.Apply([]Peer{a, b}); e != nil || calls != 2 {
		t.Fatal("repeated KDF", e, calls)
	}
	a.SpeedLimit = 10
	if e := r.Apply([]Peer{a, b}); e != nil || calls != 2 {
		t.Fatal("limit update rederived key", e, calls)
	}
	b.Password = strings.Repeat("c", 32)
	if e := r.Apply([]Peer{a, b}); e != nil || calls != 3 {
		t.Fatal("rotation must derive only changed key", e, calls)
	}
	if e := r.Apply([]Peer{b}); e != nil || calls != 3 || len(r.keys) != 1 {
		t.Fatal("revocation leaked key", e, calls)
	}
	if e := r.Apply(nil); e != nil || len(r.keys) != 0 {
		t.Fatal("empty list retained key", e)
	}
}
