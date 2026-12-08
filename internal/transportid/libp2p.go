// Package transportid validates transport-specific identifier text without
// exposing the transport library's identifier types to application packages.
package transportid

import (
	"errors"

	"github.com/libp2p/go-libp2p/core/peer"
)

func CanonicalLibp2pPeerID(text string) (string, []byte, error) {
	id, err := peer.Decode(text)
	if err != nil {
		return "", nil, err
	}
	if id.String() != text {
		return "", nil, errors.New("Peer ID is not canonical")
	}
	return id.String(), []byte(id), nil
}
