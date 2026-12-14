package mihomo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

func (c *Client) ProviderNodes(ctx context.Context) (map[string][]string, error) {
	body, status, err := c.doRequest(ctx, http.MethodGet, "/providers/proxies", nil)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, fmt.Errorf("读取节点失败 (HTTP %d)", status)
	}
	var data providersResponse
	if err = json.Unmarshal(body, &data); err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for id, provider := range data.Providers {
		for _, p := range provider.Proxies {
			if !isGroupType(p.Type) && !isDirectOrReject(p.Name) && p.Name != "" {
				out[id] = append(out[id], p.Name)
			}
		}
	}
	return out, nil
}

// Keep only fields needed by the local UI. In particular do not relay
// inbound credentials, full process paths, source addresses or headers.
type Connection struct {
	ID          string   `json:"id"`
	Process     string   `json:"process"`
	Host        string   `json:"host"`
	Port        string   `json:"port"`
	Network     string   `json:"network"`
	Inbound     string   `json:"inbound"`
	Start       string   `json:"start"`
	Upload      int64    `json:"upload"`
	Download    int64    `json:"download"`
	Chains      []string `json:"chains"`
	Rule        string   `json:"rule"`
	RulePayload string   `json:"rulePayload"`
}

type Snapshot struct {
	UploadTotal   int64        `json:"uploadTotal"`
	DownloadTotal int64        `json:"downloadTotal"`
	Connections   []Connection `json:"connections"`
}

func (c *Client) Connections(ctx context.Context) (Snapshot, error) {
	body, status, err := c.doRequest(ctx, http.MethodGet, "/connections", nil)
	if err != nil {
		return Snapshot{}, err
	}
	if status != 200 {
		return Snapshot{}, fmt.Errorf("读取连接失败 (HTTP %d)", status)
	}
	var raw struct {
		UploadTotal, DownloadTotal int64
		Connections                []struct {
			Connection
			Metadata struct {
				Host, SniffHost, DestinationIP, Network, Process, ProcessPath, InboundName, Type string
				DestinationPort                                                                  json.Number
			}
		}
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Snapshot{}, fmt.Errorf("无法解析内核连接数据")
	}
	snap := Snapshot{UploadTotal: raw.UploadTotal, DownloadTotal: raw.DownloadTotal, Connections: make([]Connection, 0, len(raw.Connections))}
	for _, row := range raw.Connections {
		conn, m := row.Connection, row.Metadata
		conn.Host = m.Host
		if conn.Host == "" {
			conn.Host = m.SniffHost
		}
		if conn.Host == "" {
			conn.Host = m.DestinationIP
		}
		name := m.Process
		if name == "" {
			name = m.ProcessPath
		}
		conn.Process = name[strings.LastIndexAny(name, "/\\")+1:]
		conn.Port = m.DestinationPort.String()
		conn.Network = m.Network
		conn.Inbound = m.InboundName
		if conn.Inbound == "" {
			conn.Inbound = m.Type
		}
		if strings.HasPrefix(strings.ToUpper(conn.Rule), "PROCESSPATH") || strings.HasPrefix(strings.ToUpper(conn.Rule), "PROCESS-PATH") {
			conn.RulePayload = ""
		}
		snap.Connections = append(snap.Connections, conn)
	}
	return snap, nil
}
