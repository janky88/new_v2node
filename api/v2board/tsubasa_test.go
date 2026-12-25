package panel

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/wyx2685/v2node/conf"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTsubasaACK(t *testing.T) {
	confirmed := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/server/tsubasa/push" || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer test-only-token" {
			t.Error("unexpected request shape")
		}
		var b struct {
			BatchID string          `json:"batch_id"`
			NodeID  int             `json:"node_id"`
			Traffic map[int][]int64 `json:"traffic"`
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil || b.BatchID != "fixed" || b.NodeID != 7 || len(b.Traffic[19]) != 2 || b.Traffic[19][0] != 3 {
			t.Error("payload mismatch")
		}
		if !confirmed {
			w.WriteHeader(409)
			return
		}
		io.WriteString(w, `{"data":true,"batch_id":"fixed"}`)
	}))
	defer srv.Close()
	c, e := New(&conf.NodeConfig{APIHost: srv.URL, Key: "test-only-token", NodeID: 7})
	if e != nil {
		t.Fatal(e)
	}
	tr := []UserTraffic{{UID: 19, Upload: 3, Download: 7}}
	if c.ReportTsubasaTraffic(context.Background(), "fixed", tr) == nil {
		t.Fatal("non-200 accepted")
	}
	confirmed = true
	if e = c.ReportTsubasaTraffic(context.Background(), "fixed", tr); e != nil {
		t.Fatal(e)
	}
}

func TestConfigAndUserSnapshot(t *testing.T) {
	protocol := "tsubasa"
	route := "[]"
	status := 200
	userStatus := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/server/config":
			w.WriteHeader(status)
			fmt.Fprintf(w, `{"protocol":%q,"listen_ip":"127.0.0.1","server_port":17000,"routes":%s,"base_config":{"push_interval":10,"pull_interval":10},"tsubasa":{"version":1}}`, protocol, route)
		case "/api/v1/server/UniProxy/user":
			w.WriteHeader(userStatus)
			if userStatus == 200 {
				io.WriteString(w, `{"users":[]}`)
			}
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c, e := New(&conf.NodeConfig{APIHost: srv.URL, NodeID: 7, Key: "test-token"})
	if e != nil {
		t.Fatal(e)
	}
	n, e := c.GetNodeInfo(context.Background())
	if e != nil || n == nil || n.Type != "tsubasa" {
		t.Fatal(n, e)
	}
	u, e := c.GetUserList(context.Background())
	if e != nil || u == nil || len(u) != 0 {
		t.Fatal("200 empty must differ from 304", u, e)
	}
	userStatus = 304
	u, e = c.GetUserList(context.Background())
	if e != nil || u != nil {
		t.Fatal("304 must mean unchanged", u, e)
	}
	route = `[{"action":"block","match":["example.test"]}]`
	if _, e = c.GetNodeInfo(context.Background()); e == nil {
		t.Fatal("unsupported route silently bypassed")
	}
	route = "[]"
	protocol = "shadowsocks"
	n, e = c.GetNodeInfo(context.Background())
	if e != nil || n == nil || n.Type != "shadowsocks" {
		t.Fatal("legacy config regression", n, e)
	}
	status = 401
	if _, e = c.GetNodeInfo(context.Background()); e == nil {
		t.Fatal("401 accepted")
	}
}
