package routepolicy

import (
	"context"
	"errors"
	"net"
	"reflect"
	"testing"
)

type resolverFunc func(context.Context, string) ([]net.IPAddr, error)

func (f resolverFunc) LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error) {
	return f(ctx, host)
}

const testPeer = "12D3KooWK99VoVxNE7XzyBwXEzW7xhK7Gpv85r9F3V3fyKSUKPH5"

func TestResolveDescriptorEndpointEnforcesPrivateAndForbiddenRoutes(t *testing.T) {
	loopback := "/ip4/127.0.0.1/tcp/4001/p2p/" + testPeer
	if _, err := ResolveDescriptorEndpoint(context.Background(), loopback, false, nil); err == nil {
		t.Fatal("allowed loopback descriptor route by default")
	}
	got, err := ResolveDescriptorEndpoint(context.Background(), loopback, true, nil)
	if err != nil || !reflect.DeepEqual(got, []string{loopback}) {
		t.Fatalf("allowed private route = %v, %v", got, err)
	}
	for _, addr := range []string{"/ip4/0.0.0.0/tcp/4001/p2p/" + testPeer, "/ip4/224.0.0.1/tcp/4001/p2p/" + testPeer} {
		if _, err := ResolveDescriptorEndpoint(context.Background(), addr, true, nil); err == nil {
			t.Errorf("allowed forbidden IP route %s", addr)
		}
	}
}

func TestResolveDNSUsesOnlyCheckedLiteralRoutes(t *testing.T) {
	resolver := resolverFunc(func(_ context.Context, host string) ([]net.IPAddr, error) {
		if host != "peer.example" {
			t.Fatalf("resolved unexpected host %q", host)
		}
		return []net.IPAddr{{IP: net.ParseIP("10.1.2.3")}, {IP: net.ParseIP("8.8.8.8")}}, nil
	})
	endpoint := "/dns4/peer.example/tcp/4001/p2p/" + testPeer
	got, err := ResolveDescriptorEndpoint(context.Background(), endpoint, false, resolver)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/ip4/8.8.8.8/tcp/4001/p2p/" + testPeer}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("checked DNS routes = %v, want %v", got, want)
	}
	if _, err := ResolveDescriptorEndpoint(context.Background(), endpoint, true, resolver); err != nil {
		t.Fatal(err)
	}
	failed := resolverFunc(func(context.Context, string) ([]net.IPAddr, error) { return nil, errors.New("DNS unavailable") })
	if _, err := ResolveDescriptorEndpoint(context.Background(), endpoint, false, failed); err == nil {
		t.Fatal("ignored DNS failure")
	}
}
