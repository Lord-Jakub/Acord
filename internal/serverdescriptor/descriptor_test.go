package serverdescriptor

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
)

func TestDescriptorFixtureAndSignatureRecreation(t *testing.T) {
	data, err := os.ReadFile("../../docs/protocols/test-vectors/milestone-4-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Descriptor struct {
			RootSeed  string `json:"root_seed_hex"`
			Payload   string `json:"payload_cbor_hex"`
			Signature string `json:"signature_hex"`
			ServerID  string `json:"server_id"`
			Endpoint  string `json:"endpoint"`
		} `json:"server_descriptor"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	v := fixture.Descriptor
	seed, _ := hex.DecodeString(v.RootSeed)
	payload, _ := hex.DecodeString(v.Payload)
	signature, _ := hex.DecodeString(v.Signature)
	d, err := Verify(payload, signature, 1700000001)
	if err != nil {
		t.Fatal(err)
	}
	if d.ServerID != v.ServerID || len(d.Endpoints) != 1 || d.Endpoints[0] != v.Endpoint {
		t.Fatalf("unexpected descriptor: %+v", d)
	}
	created, err := Create(seed, d.Sequence, d.IssuedAt, d.ExpiresAt, d.Endpoints, d.Capabilities)
	if err != nil {
		t.Fatal(err)
	}
	if string(created.Payload) != string(payload) || string(created.Signature) != string(signature) {
		t.Fatal("fixture bytes differ from recreated descriptor")
	}
}

func TestDescriptorRejectsSignatureAndFreshnessFailures(t *testing.T) {
	data, err := os.ReadFile("../../docs/protocols/test-vectors/milestone-4-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Descriptor struct {
			Payload   string `json:"payload_cbor_hex"`
			Signature string `json:"signature_hex"`
		} `json:"server_descriptor"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	payload, _ := hex.DecodeString(fixture.Descriptor.Payload)
	signature, _ := hex.DecodeString(fixture.Descriptor.Signature)
	bad := append([]byte(nil), signature...)
	bad[0] ^= 1
	if _, err := Verify(payload, bad, 1700000001); err == nil {
		t.Fatal("accepted invalid signature")
	}
	if _, err := Verify(payload, signature, 1800000000); err == nil {
		t.Fatal("accepted expired descriptor")
	}
	if _, err := Verify(payload, signature, 1699999000); err == nil {
		t.Fatal("accepted descriptor issued too far in the future")
	}
}
