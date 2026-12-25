package node

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net"
	"path/filepath"
	"strconv"

	panel "github.com/wyx2685/v2node/api/v2board"
	tsadapter "github.com/wyx2685/v2node/core/tsubasa"
)

func (c *Controller) startTsubasa(node *panel.NodeInfo) error {
	if node.Common.ServerPort < 1 || node.Common.ServerPort > 65535 {
		return fmt.Errorf("tsubasa: invalid port")
	}
	if c.conf.TrafficStateDir == "" || !filepath.IsAbs(c.conf.TrafficStateDir) {
		return fmt.Errorf("tsubasa: absolute TrafficStateDir required")
	}
	sum := sha256.Sum256([]byte(c.tag))
	o, err := tsadapter.NewOutbox(filepath.Join(c.conf.TrafficStateDir, fmt.Sprintf("%x.json", sum[:16])))
	if err != nil {
		return err
	}
	conf := node.Common.Tsubasa
	if conf == nil {
		return fmt.Errorf("tsubasa: missing settings")
	}
	rules := make([]tsadapter.BlockRule, 0, len(node.Common.Routes))
	for _, rule := range node.Common.Routes {
		rules = append(rules, tsadapter.BlockRule{Action: rule.Action, Match: rule.Match})
	}
	blocks, err := tsadapter.CompileBlockRules(rules)
	if err != nil {
		return err
	}
	r := tsadapter.New(tsadapter.Options{Blocks: blocks, Address: net.JoinHostPort(node.Common.ListenIP, strconv.Itoa(node.Common.ServerPort)), MTU: conf.MTU, Window: conf.Window, Policy: conf.Policy})
	c.tsubasa = r
	c.tsOutbox = o
	if err := c.applyTsubasa(c.userList); err != nil {
		r.Close()
		return err
	}
	c.startTasks(node)
	return nil
}
func (c *Controller) applyTsubasa(users []panel.UserInfo) error {
	peers := make([]tsadapter.Peer, 0, len(users))
	for _, u := range users {
		peers = append(peers, tsadapter.Peer{UID: u.Id, Password: u.TsubasaPassword, SpeedLimit: u.SpeedLimit, DeviceLimit: u.DeviceLimit})
	}
	return c.tsubasa.Apply(peers)
}
func (c *Controller) reportTsubasa(ctx context.Context) error {
	return c.tsOutbox.Flush(c.tsubasa, func(b tsadapter.Batch) error {
		traffic := make([]panel.UserTraffic, 0, len(b.Traffic))
		for _, t := range b.Traffic {
			traffic = append(traffic, panel.UserTraffic{UID: t.UID, Upload: t.Upload, Download: t.Download})
		}
		return c.apiClient.ReportTsubasaTraffic(ctx, b.ID, traffic)
	})
}
