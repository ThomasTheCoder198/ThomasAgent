package httpx

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

const invalidPeerIdentity = "invalid-peer"

// ClientIPResolver picks the address that rate limits count. A forwarding header is honored only
// when the direct peer is a trusted proxy; the rightmost untrusted hop is the real client.
type ClientIPResolver struct {
	header      string
	trustedNets []netip.Prefix
}

func NewClientIPResolver(trustedProxyHeader string, trustedProxyCIDRs []netip.Prefix) *ClientIPResolver {
	return &ClientIPResolver{header: trustedProxyHeader, trustedNets: append([]netip.Prefix(nil), trustedProxyCIDRs...)}
}

// Resolve returns the client address, or a fixed placeholder when the peer address is unparsable
// so such requests still share one budget instead of escaping it.
func (r *ClientIPResolver) Resolve(req *http.Request) string {
	host, _, err := net.SplitHostPort(req.RemoteAddr)
	if err != nil {
		host = req.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return invalidPeerIdentity
	}
	peer = peer.Unmap()
	if r.header == "" || !r.isTrusted(peer) {
		return peer.String()
	}
	hops := strings.Split(strings.Join(req.Header.Values(r.header), ","), ",")
	for index := len(hops) - 1; index >= 0; index-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(hops[index]))
		if err != nil {
			return peer.String()
		}
		hop = hop.Unmap()
		if !r.isTrusted(hop) {
			return hop.String()
		}
	}
	return peer.String()
}

func (r *ClientIPResolver) isTrusted(ip netip.Addr) bool {
	for _, network := range r.trustedNets {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}
