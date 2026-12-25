package panel

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/go-resty/resty/v2"
	"net"
	"net/url"
	"time"
)

// ReportTsubasaTraffic talks to the explicitly idempotent v1 contract; never
// falls back to the original UniProxy push endpoint.
func (c *Client) RequireTsubasaHTTPS() error {
	u, err := url.Parse(c.APIHost)
	if err != nil {
		return err
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && net.ParseIP(u.Hostname()) != nil && net.ParseIP(u.Hostname()).IsLoopback()) {
		return fmt.Errorf("tsubasa credentials require HTTPS")
	}
	return nil
}

func (c *Client) ReportTsubasaTraffic(ctx context.Context, batchID string, traffic []UserTraffic) error {
	if err := c.RequireTsubasaHTTPS(); err != nil {
		return err
	}
	data := make(map[int][]int64, len(traffic))
	for _, t := range traffic {
		data[t.UID] = []int64{t.Upload, t.Download}
	}
	req := map[string]any{"batch_id": batchID, "node_id": c.NodeId, "traffic": data}
	client := resty.New().SetBaseURL(c.APIHost).SetRetryCount(0).SetTimeout(15 * time.Second).SetRedirectPolicy(resty.NoRedirectPolicy())
	res, err := client.R().SetContext(ctx).SetHeader("Authorization", "Bearer "+c.Token).SetHeader("Content-Type", "application/json").SetBody(req).Post("/api/v2/server/tsubasa/push")
	if err != nil {
		return err
	}
	if res == nil || res.StatusCode() != 200 {
		return fmt.Errorf("tsubasa batch not acknowledged")
	}
	var ack struct {
		Data    bool   `json:"data"`
		BatchID string `json:"batch_id"`
	}
	if json.Unmarshal(res.Body(), &ack) != nil || !ack.Data || ack.BatchID != batchID {
		return fmt.Errorf("tsubasa batch acknowledgement mismatch")
	}
	return nil
}

// ReportTsubasaOnline reports active-flow device counts, not raw IP addresses.
func (c *Client) ReportTsubasaOnline(ctx context.Context, online map[int]int) error {
	if err := c.RequireTsubasaHTTPS(); err != nil {
		return err
	}
	client := resty.New().SetBaseURL(c.APIHost).SetRetryCount(0).SetTimeout(15 * time.Second).SetRedirectPolicy(resty.NoRedirectPolicy())
	res, err := client.R().SetContext(ctx).SetHeader("Authorization", "Bearer "+c.Token).SetHeader("Content-Type", "application/json").SetBody(map[string]any{"node_id": c.NodeId, "online": online}).Post("/api/v2/server/tsubasa/alive")
	if err != nil {
		return err
	}
	if res == nil || res.StatusCode() != 200 {
		return fmt.Errorf("tsubasa online update rejected")
	}
	var ack struct {
		Data bool `json:"data"`
	}
	if json.Unmarshal(res.Body(), &ack) != nil || !ack.Data {
		return fmt.Errorf("tsubasa online acknowledgement invalid")
	}
	return nil
}
