// Package routepolicy resolves descriptor routes and filters forbidden destinations.
package routepolicy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"

	"github.com/Lord-Jakub/Acord/internal/transportid"
	ma "github.com/multiformats/go-multiaddr"
)

// Resolver is the DNS boundary used for deterministic route-policy tests.
type Resolver interface {
	LookupIPAddr(context.Context, string) ([]net.IPAddr, error)
}

// SystemResolver uses Go's system DNS resolver.
type SystemResolver struct{}

func (SystemResolver) LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error) {
	return net.DefaultResolver.LookupIPAddr(ctx, host)
}

// ResolveDescriptorEndpoint converts a signed endpoint into checked literal-IP routes.
// Returned addresses never trigger a second DNS lookup during the subsequent dial.
func ResolveDescriptorEndpoint(ctx context.Context, endpoint string, allowPrivate bool, resolver Resolver) ([]string, error) {
	a, err := ma.NewMultiaddr(endpoint)
	if err != nil || a.String() != endpoint {
		return nil, errors.New("descriptor endpoint is not canonical")
	}
	parts := ma.Split(a)
	if len(parts) != 3 {
		return nil, errors.New("descriptor endpoint must be address, TCP and Peer ID")
	}
	addressProtocol := parts[0].Protocols()[0].Code
	port, err := parts[1].ValueForProtocol(ma.P_TCP)
	if err != nil {
		return nil, errors.New("descriptor endpoint must use TCP")
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return nil, errors.New("descriptor endpoint port is invalid")
	}
	peerID, err := parts[2].ValueForProtocol(ma.P_P2P)
	if err != nil {
		return nil, errors.New("descriptor endpoint must end in Peer ID")
	}
	if _, _, err := transportid.CanonicalLibp2pPeerID(peerID); err != nil {
		return nil, errors.New("descriptor endpoint Peer ID is not canonical")
	}
	var ips []net.IPAddr
	switch addressProtocol {
	case ma.P_IP4, ma.P_IP6:
		text, err := parts[0].ValueForProtocol(addressProtocol)
		if err != nil {
			return nil, err
		}
		ip := net.ParseIP(text)
		if ip == nil {
			return nil, errors.New("invalid descriptor IP address")
		}
		ips = []net.IPAddr{{IP: ip}}
	case ma.P_DNS4, ma.P_DNS6:
		host, err := parts[0].ValueForProtocol(addressProtocol)
		if err != nil {
			return nil, err
		}
		if resolver == nil {
			resolver = SystemResolver{}
		}
		ips, err = resolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("resolve descriptor host: %w", err)
		}
	default:
		return nil, errors.New("unsupported descriptor address protocol")
	}
	out := make([]string, 0, len(ips))
	seen := map[string]bool{}
	for _, candidate := range ips {
		ip := candidate.IP
		if addressProtocol == ma.P_DNS4 && ip.To4() == nil || addressProtocol == ma.P_DNS6 && ip.To4() != nil {
			continue
		}
		if !eligible(ip, allowPrivate) {
			continue
		}
		if v4 := ip.To4(); v4 != nil {
			ip = v4
		} else {
			ip = ip.To16()
		}
		if ip == nil {
			continue
		}
		version := "ip6"
		if ip.To4() != nil {
			version = "ip4"
		}
		resolved := fmt.Sprintf("/%s/%s/tcp/%s/p2p/%s", version, ip.String(), port, peerID)
		if seen[resolved] {
			continue
		}
		seen[resolved] = true
		out = append(out, resolved)
	}
	if len(out) == 0 {
		return nil, errors.New("descriptor endpoint has no route permitted by local policy")
	}
	return out, nil
}

func eligible(ip net.IP, allowPrivate bool) bool {
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	private := ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
	if private {
		return allowPrivate
	}
	return ip.IsGlobalUnicast()
}
