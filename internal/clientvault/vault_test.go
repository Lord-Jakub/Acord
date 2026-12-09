package clientvault

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func TestEncryptDecryptAndAuthentication(t *testing.T) {
	entropy := bytes.Repeat([]byte{0x2a}, 32)
	data, err := encrypt(entropy, []byte("correct horse battery staple"), bytes.NewReader(append(bytes.Repeat([]byte{0x01}, 16), bytes.Repeat([]byte{0x02}, 12)...)))
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > maxVaultBytes {
		t.Fatalf("vault length = %d", len(data))
	}
	got, err := Decrypt(data, "correct horse battery staple")
	if err != nil || !bytes.Equal(got, entropy) {
		t.Fatalf("decrypted entropy = %x, err=%v", got, err)
	}
	if _, err := Decrypt(data, "wrong passphrase"); err == nil {
		t.Fatal("accepted wrong passphrase")
	}
	data[len(data)-1] ^= 1
	if _, err := Decrypt(data, "correct horse battery staple"); err == nil {
		t.Fatal("accepted modified ciphertext")
	}
}

func TestVaultDeterministicFixture(t *testing.T) {
	entropy, _ := hex.DecodeString("000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	randomBytes := append(bytes.Repeat([]byte{0x00}, 16), bytes.Repeat([]byte{0x11}, 12)...)
	data, err := encrypt(entropy, []byte("test passphrase"), bytes.NewReader(randomBytes))
	if err != nil {
		t.Fatal(err)
	}
	want := "8a017041636f72642075736572207661756c7401686172676f6e3269641a00010000030450000000000000000000000000000000004c111111111111111111111111583442ec4d029fc6a007ee40330a2d6004852f0f5b8e51057257b45fc7b4b296f82c7a6837e3d3b46dafe90162983d25825c2439ac66"
	if hex.EncodeToString(data) != want {
		t.Fatalf("vault fixture = %x", data)
	}
}

func TestRejectsInvalidInputs(t *testing.T) {
	if _, err := Encrypt(make([]byte, 31), "password"); err == nil {
		t.Fatal("accepted short entropy")
	}
	if _, err := Encrypt(make([]byte, 32), ""); err == nil {
		t.Fatal("accepted empty passphrase")
	}
	if _, err := Decrypt(make([]byte, maxVaultBytes+1), "password"); err == nil {
		t.Fatal("accepted oversized vault")
	}
}
