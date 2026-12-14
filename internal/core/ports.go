package core

import (
	"context"
	"fmt"
	"net"
	"time"
)

// CheckAvailable excludes the current core's own listeners during preflight,
// so two roles can exchange ports. The manager checks again after Stop.
func (p Ports) CheckAvailable(current Ports) error {
	seen := map[int]bool{}
	ports := []int{p.Mixed, p.Controller, p.AIDedicated, p.SpeedTest}
	for _, port := range ports {
		if port < 1 || port > 65535 {
			return fmt.Errorf("端口必须为 1 到 65535 之间的整数")
		}
		if seen[port] {
			return fmt.Errorf("端口 %d 重复，请为每个服务设置不同的端口", port)
		}
		seen[port] = true
	}
	for _, port := range ports {
		if port != current.Mixed && port != current.Controller && port != current.AIDedicated && port != current.SpeedTest && !portFree(port) {
			return fmt.Errorf("TCP 端口 %d 已被占用或不可用", port)
		}
		if (port == p.Mixed || port == p.AIDedicated) && port != current.Mixed && port != current.AIDedicated {
			conn, err := net.ListenPacket("udp4", fmt.Sprintf("127.0.0.1:%d", port))
			if err != nil {
				return fmt.Errorf("UDP 端口 %d 已被占用或不可用", port)
			}
			conn.Close()
		}
	}
	return nil
}

// A responding controller alone does not mean every listener was bound.
func (p Ports) waitListeners(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	dialer := net.Dialer{Timeout: 200 * time.Millisecond}
	for _, port := range []int{p.Mixed, p.AIDedicated, p.SpeedTest} {
		for {
			conn, err := dialer.DialContext(ctx, "tcp4", fmt.Sprintf("127.0.0.1:%d", port))
			if err == nil {
				conn.Close()
				break
			}
			select {
			case <-ctx.Done():
				return fmt.Errorf("代理端口 %d 未能启动", port)
			case <-time.After(80 * time.Millisecond):
			}
		}
	}
	return nil
}
