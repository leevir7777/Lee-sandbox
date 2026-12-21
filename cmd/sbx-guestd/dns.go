package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/leevir7777/Lee-sandbox/internal/sbxguest"
)

// dnsForwarder answers DNS inside the guest on DNSListen. Every query is
// carried over TCP through the host proxy to one of the configured resolvers,
// where the host sing-box's hijack-dns rule answers it over its own DoH path.
// No packet ever reaches a resolver directly: the firewall drops DNS to
// everywhere but the host proxy, so this forwarder is the only resolver.
type dnsForwarder struct {
	dialer    socks5Dialer
	resolvers []string
	udp       *net.UDPConn
	tcp       net.Listener
	timeout   time.Duration
	once      sync.Once
}

const dnsExchangeTimeout = 10 * time.Second

func newDNSForwarder(cfg sbxguest.Config) (*dnsForwarder, error) {
	cfg = cfg.WithDefaults()
	addr, err := net.ResolveUDPAddr("udp", cfg.DNSListen)
	if err != nil {
		return nil, fmt.Errorf("dns listen %s: %w", cfg.DNSListen, err)
	}
	udp, err := net.ListenUDP("udp", addr)
	if err != nil {
		return nil, fmt.Errorf("dns listen %s: %w", cfg.DNSListen, err)
	}
	lc := net.ListenConfig{}
	tcp, err := lc.Listen(context.Background(), "tcp", cfg.DNSListen)
	if err != nil {
		udp.Close()
		return nil, fmt.Errorf("dns listen %s: %w", cfg.DNSListen, err)
	}
	f := &dnsForwarder{
		dialer:    socks5Dialer{addr: sbxguest.ProxyAddr(cfg), username: cfg.ProxyUsername, password: cfg.ProxyPassword, timeout: dnsExchangeTimeout},
		udp:       udp,
		tcp:       tcp,
		timeout:   dnsExchangeTimeout,
		resolvers: append([]string(nil), cfg.DNSResolvers...),
	}
	go f.serveTCP()
	return f, nil
}

// Close ends both listeners.
func (f *dnsForwarder) Close() {
	f.once.Do(func() {
		f.udp.Close()
		f.tcp.Close()
	})
}

// Serve answers UDP queries until ctx ends or the listener is closed.
func (f *dnsForwarder) Serve(ctx context.Context) {
	buf := make([]byte, 65535)
	for {
		n, client, err := f.udp.ReadFromUDP(buf)
		if err != nil {
			return
		}
		query := make([]byte, n)
		copy(query, buf[:n])
		go func() {
			reply, err := f.exchange(ctx, query)
			if err != nil {
				return
			}
			f.udp.WriteToUDP(reply, client)
		}()
	}
}

func (f *dnsForwarder) serveTCP() {
	for {
		conn, err := f.tcp.Accept()
		if err != nil {
			return
		}
		go func() {
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(f.timeout))
			query, err := readFrame(conn)
			if err != nil {
				return
			}
			reply, err := f.exchange(context.Background(), query)
			if err != nil {
				return
			}
			conn.SetDeadline(time.Now().Add(f.timeout))
			writeFrame(conn, reply)
		}()
	}
}

// exchange carries one query through the proxy to the first resolver that
// answers it.
func (f *dnsForwarder) exchange(ctx context.Context, query []byte) ([]byte, error) {
	if len(query) < 12 {
		return nil, errors.New("dns query is shorter than a header")
	}
	var last error
	for _, resolver := range f.resolvers {
		reply, err := f.exchangeWith(ctx, resolver, query)
		if err == nil {
			return reply, nil
		}
		last = err
	}
	return nil, last
}

func (f *dnsForwarder) exchangeWith(ctx context.Context, resolver string, query []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, f.timeout)
	defer cancel()
	conn, err := f.dialer.Dial(ctx, resolver)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(f.timeout))
	if err := writeFrame(conn, query); err != nil {
		return nil, err
	}
	reply, err := readFrame(conn)
	if err != nil {
		return nil, err
	}
	if len(reply) < 12 {
		return nil, errors.New("dns reply is shorter than a header")
	}
	return reply, nil
}

// A DNS-over-TCP frame is the message behind its 16-bit length.
func readFrame(r io.Reader) ([]byte, error) {
	var head [2]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, fmt.Errorf("read dns frame: %w", err)
	}
	frame := make([]byte, binary.BigEndian.Uint16(head[:]))
	if _, err := io.ReadFull(r, frame); err != nil {
		return nil, fmt.Errorf("read dns frame: %w", err)
	}
	return frame, nil
}

func writeFrame(w io.Writer, frame []byte) error {
	if len(frame) > 65535 {
		return errors.New("dns frame is too long")
	}
	head := []byte{byte(len(frame) >> 8), byte(len(frame))}
	if _, err := w.Write(head); err != nil {
		return fmt.Errorf("write dns frame: %w", err)
	}
	if _, err := w.Write(frame); err != nil {
		return fmt.Errorf("write dns frame: %w", err)
	}
	return nil
}
