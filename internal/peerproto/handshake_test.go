package peerproto

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"
)

type unavailableDeadlineStream struct{ net.Conn }

func (s unavailableDeadlineStream) SetDeadline(time.Time) error {
	return errors.New("deadline unavailable")
}

func testLocal(t *testing.T, seed byte, peer []byte) LocalIdentity {
	t.Helper()
	root := make([]byte, 32)
	for i := range root {
		root[i] = seed
	}
	local, err := NewLocal(root, peer, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return local
}

func TestVerifyHelloRejectsPeerIdentityAndAdmissionPolicy(t *testing.T) {
	peer := []byte("authenticated transport peer")
	remote := testLocal(t, 11, peer)
	encoded, err := encoder.Marshal(MakeHello(remote))
	if err != nil {
		t.Fatal(err)
	}
	var hello any
	if err := decoder.Unmarshal(encoded, &hello); err != nil {
		t.Fatal(err)
	}
	base := Policy{}
	for _, tc := range []struct {
		name   string
		policy Policy
		peer   []byte
		code   uint64
	}{
		{"transport mismatch", base, []byte("different peer"), 2},
		{"denylist", Policy{Denylist: map[string]bool{remote.ServerID: true}}, peer, 4},
		{"allowlist", Policy{Allowlist: map[string]bool{"acord:srv1:" + string(make([]byte, 52)): true}}, peer, 4},
		{"pinned peer mismatch", Policy{Pinned: map[string][]byte{remote.ServerID: []byte("different peer")}}, peer, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := NewHandler(LocalIdentity{}, tc.policy, nil)
			_, err := h.verifyHello(hello, tc.peer)
			if err == nil || errorCode(err) != tc.code {
				t.Fatalf("verifyHello error = %v, code %d; want %d", err, errorCode(err), tc.code)
			}
		})
	}
}

func TestVerifyHelloAcceptsUnknownCapabilitiesWithinFrameLimit(t *testing.T) {
	peer := []byte("remote peer")
	remote := testLocal(t, 19, peer)
	caps := []string{"probe/1"}
	for i := 0; i < 80; i++ {
		caps = append(caps, fmt.Sprintf("z/cap-%03d", i))
	}
	encoded, err := encoder.Marshal([]any{uint64(1), remote.ServerID, remote.RootPublic, remote.Binding.Payload, remote.Binding.Signature, caps})
	if err != nil {
		t.Fatal(err)
	}
	var hello any
	if err := decoder.Unmarshal(encoded, &hello); err != nil {
		t.Fatalf("decode protocol-bounded capability list: %v", err)
	}
	h := NewHandler(LocalIdentity{}, Policy{}, nil)
	if _, err := h.verifyHello(hello, peer); err != nil {
		t.Fatalf("unknown optional capabilities rejected: %v", err)
	}
}

func TestExchangeFailsIfStreamCannotEnforceDeadline(t *testing.T) {
	local := testLocal(t, 12, []byte("local peer"))
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	h := NewHandler(local, Policy{}, nil)
	_, err := h.Exchange(context.Background(), unavailableDeadlineStream{a}, []byte("remote peer"))
	if err == nil || !contains(err.Error(), "set handshake deadline") {
		t.Fatalf("deadline error = %v", err)
	}
}

func TestExchangeHonorsEarlierContextDeadline(t *testing.T) {
	local := testLocal(t, 13, []byte("local peer"))
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	remoteRead := make(chan error, 1)
	go func() {
		if _, err := readFrame(b); err != nil {
			remoteRead <- err
			return
		}
		// Deliberately leave the hello unanswered.
		remoteRead <- nil
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	h := NewHandler(local, Policy{}, nil)
	_, err := h.Exchange(ctx, a, []byte("remote peer"))
	if err == nil {
		t.Fatal("handshake succeeded without a remote hello")
	}
	if readErr := <-remoteRead; readErr != nil {
		t.Fatalf("remote could not read local hello: %v", readErr)
	}
}

func TestExchangeReturnsWhenPeerDisconnects(t *testing.T) {
	local := testLocal(t, 16, []byte("local peer"))
	a, b := net.Pipe()
	defer a.Close()
	h := NewHandler(local, Policy{}, nil)
	remoteRead := make(chan error, 1)
	go func() {
		_, err := readFrame(b)
		_ = b.Close()
		remoteRead <- err
	}()
	if _, err := h.Exchange(context.Background(), a, []byte("remote peer")); err == nil {
		t.Fatal("handshake succeeded after peer disconnect")
	}
	if err := <-remoteRead; err != nil {
		t.Fatalf("remote could not read local hello: %v", err)
	}
}

func TestExchangeRejectsMalformedHello(t *testing.T) {
	local := testLocal(t, 14, []byte("local peer"))
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	h := NewHandler(local, Policy{}, nil)
	result := make(chan error, 1)
	go func() {
		_, err := h.Exchange(context.Background(), a, []byte("remote peer"))
		result <- err
	}()
	if _, err := readFrame(b); err != nil {
		t.Fatal(err)
	}
	if err := writeFrame(b, []any{uint64(1), "broken"}); err != nil {
		t.Fatal(err)
	}
	reject, err := readFrame(b)
	if err != nil {
		t.Fatal(err)
	}
	if rejected, code := isReject(reject); !rejected || code != 1 {
		t.Fatalf("malformed hello reject = %#v", reject)
	}
	if err := <-result; err == nil {
		t.Fatal("malformed hello accepted")
	}
}

func TestExchangeRejectsProbeNonceMismatch(t *testing.T) {
	local := testLocal(t, 17, []byte("local peer"))
	remotePeer := []byte("remote peer")
	remote := testLocal(t, 18, remotePeer)
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	h := NewHandler(local, Policy{}, nil)
	result := make(chan error, 1)
	go func() {
		_, err := h.Exchange(context.Background(), a, remotePeer)
		result <- err
	}()
	if _, err := readFrame(b); err != nil {
		t.Fatal(err)
	}
	if err := writeFrame(b, MakeHello(remote)); err != nil {
		t.Fatal(err)
	}
	request, err := readFrame(b)
	if err != nil {
		t.Fatal(err)
	}
	fields, err := array(request, 2)
	if err != nil || fields[0] != uint64(2) {
		t.Fatalf("local probe request = %#v, %v", request, err)
	}
	if err := writeFrame(b, []any{uint64(2), make([]byte, 32)}); err != nil {
		t.Fatal(err)
	}
	if _, err := readFrame(b); err != nil { // response to our deliberately supplied nonce
		t.Fatal(err)
	}
	if err := writeFrame(b, []any{uint64(3), make([]byte, 32)}); err != nil {
		t.Fatal(err)
	}
	if reject, err := readFrame(b); err != nil {
		t.Fatal(err)
	} else if rejected, code := isReject(reject); !rejected || code != 1 {
		t.Fatalf("nonce mismatch reject = %#v", reject)
	}
	if err := <-result; err == nil {
		t.Fatal("probe nonce mismatch accepted")
	}
}

func TestBindingIdentityDoesNotDependOnEndpointOrTransportPeer(t *testing.T) {
	root := make([]byte, 32)
	for i := range root {
		root[i] = 15
	}
	first, err := NewLocal(root, []byte("peer-a"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewLocal(root, []byte("peer-b"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if first.ServerID != second.ServerID {
		t.Fatalf("endpoint/transport change altered server ID: %q != %q", first.ServerID, second.ServerID)
	}
}
