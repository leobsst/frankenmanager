package embeddns

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/coredns/caddy"
	"github.com/coredns/coredns/core/dnsserver"
	"github.com/coredns/coredns/plugin"
	"github.com/coredns/coredns/request"
	"github.com/miekg/dns"

	"github.com/leobsst/frankenmanager/internal/core/access"
)

// clients is the "clients" plugin. It answers REFUSED to a query from
// outside the local networks: the server listens on every interface and
// forwards to public resolvers, so a host with a public address would
// otherwise be an open resolver. It reports the client IP of the other
// queries to Options.OnQuery, then hands them on, narrowing their answers
// (see reachable). Takes no argument.
type clients struct{ next plugin.Handler }

func registerClients() {
	plugin.Register("clients", func(c *caddy.Controller) error {
		c.Next() // the directive name
		if c.NextArg() {
			return plugin.Error("clients", c.ArgErr())
		}
		dnsserver.GetConfig(c).AddPlugin(func(next plugin.Handler) plugin.Handler {
			return clients{next: next}
		})
		return nil
	})
}

func (c clients) Name() string { return "clients" }

func (c clients) ServeDNS(ctx context.Context, w dns.ResponseWriter, r *dns.Msg) (int, error) {
	state := request.Request{W: w, Req: r}
	ip := state.IP()
	if !localClient(ip) {
		m := new(dns.Msg)
		m.SetRcode(r, dns.RcodeRefused)
		_ = w.WriteMsg(m)
		return dns.RcodeSuccess, nil // answered
	}
	if report := onQuery.Load(); report != nil {
		(*report)(ip)
	}
	return plugin.NextOrFailure(c.Name(), c.next, ctx, reachable{w, ip}, r)
}

// reachable narrows the answers holding several IPs of this machine
// (Wi-Fi, Ethernet, VPN...) to the one the client reaches: it may know no
// route to the others, and would wait for a timeout on them. The other
// answers are left alone.
type reachable struct {
	dns.ResponseWriter
	client string
}

func (w reachable) WriteMsg(m *dns.Msg) error {
	if len(m.Answer) > 1 {
		if rr := addressRecord(m.Answer, localIPFor(w.client)); rr != nil {
			narrowed := *m // the cache may keep m
			narrowed.Answer = []dns.RR{rr}
			m = &narrowed
		}
	}
	return w.ResponseWriter.WriteMsg(m)
}

// addressRecord returns the record of ip when rrs are all A records and one
// is ip, nil otherwise.
func addressRecord(rrs []dns.RR, ip net.IP) dns.RR {
	var found dns.RR
	for _, rr := range rrs {
		a, ok := rr.(*dns.A)
		if !ok {
			return nil
		}
		if a.A.Equal(ip) {
			found = rr
		}
	}
	return found
}

// localIPFor returns the IP of this machine on the network of client, nil
// when unknown: the source address the system chooses to reach it, which
// also covers the clients behind a VPN. The UDP "connection" sends no
// packet.
func localIPFor(client string) net.IP {
	conn, err := net.Dial("udp", net.JoinHostPort(client, "53"))
	if err != nil {
		return nil
	}
	defer func() { _ = conn.Close() }()
	if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok {
		return addr.IP
	}
	return nil
}

// localClient reports whether ip may use the server: a local network
// address (private, ULA, link-local, loopback, CGNAT, as for the remote
// access in lan mode) or one of a network an interface of this machine is
// on (a LAN with public IPv6 addresses).
func localClient(ip string) bool {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	if access.Private(addr) {
		return true
	}
	for _, p := range onLinkPrefixes() {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// onLinkPrefixes returns the networks of this machine's interfaces,
// refreshed at most every 30 s (addresses change with the network).
var onLinkPrefixes = func() func() []netip.Prefix {
	var (
		mu      sync.Mutex
		cached  []netip.Prefix
		checked time.Time
	)
	return func() []netip.Prefix {
		mu.Lock()
		defer mu.Unlock()
		if time.Since(checked) < 30*time.Second {
			return cached
		}
		checked = time.Now()
		cached = nil
		addrs, err := net.InterfaceAddrs()
		if err != nil {
			return nil
		}
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip, ok := netip.AddrFromSlice(n.IP)
			if !ok {
				continue
			}
			ones, _ := n.Mask.Size()
			// A host route (/32, /128) says nothing about the network
			if ip = ip.Unmap(); ones > 0 && ones < ip.BitLen() {
				cached = append(cached, netip.PrefixFrom(ip, ones).Masked())
			}
		}
		return cached
	}
}()
