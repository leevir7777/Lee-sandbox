package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"
)

// socks5Dialer opens TCP connections through the host sing-box's vm-socks-in
// inbound with the username and password the configuration carries. It is the
// one way out of the guest the firewall leaves open.
type socks5Dialer struct {
	addr     string
	username string
	password string
	timeout  time.Duration
}

const (
	socks5Version  = 0x05
	socks5Connect  = 0x01
	socks5NoAuth   = 0x00
	socks5UserPass = 0x02
)

var errSocks5 = errors.New("socks5 handshake failed")

// Dial connects to target (host:port) through the proxy.
func (d socks5Dialer) Dial(ctx context.Context, target string) (net.Conn, error) {
	host, portText, err := net.SplitHostPort(target)
	if err != nil {
		return nil, fmt.Errorf("socks5 target %q: %w", target, err)
	}
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", d.addr)
	if err != nil {
		return nil, fmt.Errorf("reach proxy %s: %w", d.addr, err)
	}
	if d.timeout > 0 {
		conn.SetDeadline(time.Now().Add(d.timeout))
		defer conn.SetDeadline(time.Time{})
	}
	if err := d.handshake(conn, host, portText); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

func (d socks5Dialer) handshake(conn net.Conn, host, portText string) error {
	method := byte(socks5NoAuth)
	if d.username != "" || d.password != "" {
		method = byte(socks5UserPass)
	}
	if _, err := conn.Write([]byte{socks5Version, 1, method}); err != nil {
		return fmt.Errorf("%w: %v", errSocks5, err)
	}
	reply := make([]byte, 2)
	if _, err := readFull(conn, reply); err != nil {
		return fmt.Errorf("%w: %v", errSocks5, err)
	}
	if reply[0] != socks5Version || reply[1] != method {
		return fmt.Errorf("%w: proxy chose method %d", errSocks5, reply[1])
	}
	if method == socks5UserPass {
		auth := []byte{1, byte(len(d.username))}
		auth = append(auth, d.username...)
		auth = append(auth, byte(len(d.password)))
		auth = append(auth, d.password...)
		if _, err := conn.Write(auth); err != nil {
			return fmt.Errorf("%w: %v", errSocks5, err)
		}
		if _, err := readFull(conn, reply[:1]); err != nil {
			return fmt.Errorf("%w: %v", errSocks5, err)
		}
		if reply[0] != 0 {
			return fmt.Errorf("%w: proxy rejected the credentials", errSocks5)
		}
	}
	port, err := parsePort(portText)
	if err != nil {
		return err
	}
	request := []byte{socks5Version, socks5Connect, 0}
	if addr, err := netip.ParseAddr(host); err == nil {
		switch {
		case addr.Is4():
			request = append(request, 0x01)
			request = append(request, addr.AsSlice()...)
		default:
			request = append(request, 0x04)
			request = append(request, addr.AsSlice()...)
		}
	} else {
		if len(host) > 255 {
			return fmt.Errorf("%w: target name is too long", errSocks5)
		}
		request = append(request, 0x03, byte(len(host)))
		request = append(request, host...)
	}
	request = append(request, byte(port>>8), byte(port))
	if _, err := conn.Write(request); err != nil {
		return fmt.Errorf("%w: %v", errSocks5, err)
	}
	head := make([]byte, 4)
	if _, err := readFull(conn, head); err != nil {
		return fmt.Errorf("%w: %v", errSocks5, err)
	}
	if head[0] != socks5Version {
		return fmt.Errorf("%w: reply version %d", errSocks5, head[0])
	}
	if head[1] != 0 {
		return fmt.Errorf("%w: proxy replied %d", errSocks5, head[1])
	}
	var bound int
	switch head[3] {
	case 0x01:
		bound = 4
	case 0x04:
		bound = 16
	case 0x03:
		if _, err := readFull(conn, head[:1]); err != nil {
			return fmt.Errorf("%w: %v", errSocks5, err)
		}
		bound = int(head[0])
	default:
		return fmt.Errorf("%w: reply address type %d", errSocks5, head[3])
	}
	if _, err := readFull(conn, make([]byte, bound+2)); err != nil {
		return fmt.Errorf("%w: %v", errSocks5, err)
	}
	return nil
}

func parsePort(text string) (int, error) {
	var port int
	if _, err := fmt.Sscanf(text, "%d", &port); err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("socks5 target port %q", text)
	}
	return port, nil
}

func readFull(conn net.Conn, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := conn.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}
