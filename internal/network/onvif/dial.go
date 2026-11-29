package onvif

import (
	"context"
	"fmt"
	"net"
)

// dialTCP 是 net.Dialer 的薄封装，把「主机:端口」的拼接与 context
// 一起处理，避免每个调用点重复 fmt.Sprintf。
func dialTCP(ctx context.Context, host string, port int) (net.Conn, error) {
	dialer := &net.Dialer{}

	return dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, fmt.Sprintf("%d", port)))
}
