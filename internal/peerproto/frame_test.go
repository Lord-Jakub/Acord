package peerproto

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"testing"
)

func TestFrameRejectsZeroOversizedNoncanonicalAndTrailingPayloads(t *testing.T) {
	for _, size := range []uint32{0, MaxFrame + 1} {
		var input [4]byte
		binary.BigEndian.PutUint32(input[:], size)
		if _, err := readFrame(bytes.NewReader(input[:])); err == nil {
			t.Fatalf("accepted frame size %d", size)
		}
	}
	for _, payload := range [][]byte{{0x18, 0x01}, {0x01, 0x02}} {
		input := make([]byte, 4+len(payload))
		binary.BigEndian.PutUint32(input[:4], uint32(len(payload)))
		copy(input[4:], payload)
		if _, err := readFrame(bytes.NewReader(input)); err == nil {
			t.Fatalf("accepted invalid CBOR payload %x", payload)
		}
	}
}

func TestFrameAllowsCapabilityArraysBoundedByFrameSize(t *testing.T) {
	caps := make([]string, 65)
	caps[0] = "probe/1"
	for i := 1; i < len(caps); i++ {
		caps[i] = fmt.Sprintf("z/%03d", i)
	}
	frame := new(bytes.Buffer)
	if err := writeFrame(frame, []any{uint64(1), "id", make([]byte, 32), []byte{1}, make([]byte, 64), caps}); err != nil {
		t.Fatal(err)
	}
	if _, err := readFrame(frame); err != nil {
		t.Fatalf("protocol-valid capability list rejected: %v", err)
	}
}
