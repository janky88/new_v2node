package core

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	panel "github.com/wyx2685/v2node/api/v2board"
	"github.com/wyx2685/v2node/conf"
	"github.com/wyx2685/v2node/limiter"
	"io"
	"net"
	"testing"
	"time"
)

func TestLegacyVlessLoopback(t *testing.T) {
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
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	reserve, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	addr := reserve.Addr().(*net.TCPAddr)
	reserve.Close()
	info := &panel.NodeInfo{Id: 9, Type: "vless", Tag: "legacy-loop", Common: &panel.CommonNode{Protocol: "vless", ListenIP: "127.0.0.1", ServerPort: addr.Port, Network: "tcp"}}
	// The stock Xray firewall correctly refuses loopback. Allow only this exact
	// throwaway echo address/port in the test fixture, not production defaults.
	fixture := fmt.Sprintf(`{"tag":"fixture-echo","protocol":"freedom","settings":{"firewall":[{"action":"allow","ip":["127.0.0.1/32"],"port":"%d"},{"action":"block","delay":0}]}}`, echo.Addr().(*net.TCPAddr).Port)
	info.Common.Routes = []panel.Route{{Action: "default_out", ActionValue: &fixture}}
	user := panel.UserInfo{Id: 41, Uuid: "f67c9bca-44b3-4561-bf65-c493cc8bb421"}
	limiter.Init()
	limiter.AddLimiter(info.Type, info.Tag, []panel.UserInfo{user}, map[int]int{})
	defer limiter.DeleteLimiter(info.Tag)
	core := New(conf.New())
	if e = core.Start([]*panel.NodeInfo{info}); e != nil {
		t.Fatal(e)
	}
	defer core.Close()
	if e = core.AddNode(info.Tag, info); e != nil {
		t.Fatal(e)
	}
	if _, e = core.AddUsers(&AddUsersParams{Tag: info.Tag, NodeInfo: info, Users: []panel.UserInfo{user}}); e != nil {
		t.Fatal(e)
	}
	conn, e := net.DialTimeout("tcp", addr.String(), 3*time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(4 * time.Second))
	uuid, _ := hex.DecodeString("f67c9bca44b34561bf65c493cc8bb421")
	request := append([]byte{0}, uuid...)
	request = append(request, 0, 1)
	port := make([]byte, 2)
	binary.BigEndian.PutUint16(port, uint16(echo.Addr().(*net.TCPAddr).Port))
	request = append(request, port...)
	request = append(request, 1, 127, 0, 0, 1)
	payload := []byte("legacy-xray-vless-echo")
	request = append(request, payload...)
	if _, e = conn.Write(request); e != nil {
		t.Fatal(e)
	}
	buf := make([]byte, 2+len(payload))
	if _, e = io.ReadFull(conn, buf); e != nil || !bytes.Equal(buf[2:], payload) {
		t.Fatalf("legacy echo %x %v", buf, e)
	}
	if buf[0] != 0 || buf[1] != 0 {
		t.Fatal("unexpected VLESS trailer")
	}
	var tr []panel.UserTraffic
	for i := 0; i < 10; i++ {
		tr, e = core.GetUserTrafficSlice(info.Tag, 0)
		if e != nil {
			t.Fatal(e)
		}
		if len(tr) > 0 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if len(tr) != 1 || tr[0].UID != 41 || tr[0].Upload != int64(len(payload)) || tr[0].Download != int64(len(payload)) {
		t.Fatalf("legacy accounting %+v", tr)
	}
}
