package ssh

import (
	"io"
	"net"
)

// SSH channels do not implement deadlines. An in-memory pipe supplies net.Conn
// deadline semantics without opening a local port or changing the SSH session's
// shared TCP deadlines (which would affect other channels).
type forwardedConn struct {
	net.Conn
	local   net.Addr
	remote  net.Addr
	channel net.Conn
	bridge  net.Conn
}

func withDeadlines(channel net.Conn) net.Conn {
	conn, bridge := net.Pipe()
	copyStream := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		_ = bridge.Close()
		_ = channel.Close()
	}
	go copyStream(bridge, channel)
	go copyStream(channel, bridge)
	return &forwardedConn{Conn: conn, local: channel.LocalAddr(), remote: channel.RemoteAddr(), channel: channel, bridge: bridge}
}

func (c *forwardedConn) Close() error {
	_ = c.channel.Close()
	_ = c.bridge.Close()
	return c.Conn.Close()
}

func (c *forwardedConn) LocalAddr() net.Addr  { return c.local }
func (c *forwardedConn) RemoteAddr() net.Addr { return c.remote }
