package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadDefaultsAndResolvesPaths(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.json")
	content := `{"config_version":1,"identity":{"keystore_path":"./server.key"}}`
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Identity.KeystorePath != filepath.Join(dir, "server.key") {
		t.Fatalf("keystore path = %q", c.Identity.KeystorePath)
	}
	if c.Network.PeerStatePath != c.Identity.KeystorePath+".peers.json" {
		t.Fatalf("peer path = %q", c.Network.PeerStatePath)
	}
	if c.Health.ListenAddress != "127.0.0.1:8081" || c.ShutdownTimeoutSeconds != 10 || len(c.Network.ListenMultiaddrs) != 1 {
		t.Fatal("v1 defaults not applied")
	}
}

func TestLoadRejectsDuplicateUnknownAndTrailingJSON(t *testing.T) {
	for _, input := range []string{
		`{"config_version":1,"config_version":1,"identity":{"keystore_path":"x"}}`,
		`{"config_version":1,"identity":{"keystore_path":"x"},"other":true}`,
		`{"config_version":1,"identity":{"keystore_path":"x"}} {}`,
		`{"config_version":1,"identity":{"keystore_path":"x"},"network":{"bootstrap_peers":null}}`,
		`{"config_version":1.0,"identity":{"keystore_path":"x"}}`,
	} {
		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(path, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatalf("accepted invalid config %s", input)
		}
	}
}

func TestValidateRejectsNonLoopbackHealthAndUnsupportedTransport(t *testing.T) {
	c := Config{ConfigVersion: 1}
	c.Identity.KeystorePath = "server.key"
	c.Health.ListenAddress = "0.0.0.0:8081"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Fatalf("health validation error = %v", err)
	}
	c = Config{ConfigVersion: 1}
	c.Identity.KeystorePath = "server.key"
	c.Network.ListenMultiaddrs = []string{"/ip4/127.0.0.1/udp/0"}
	if err := c.Validate(); err == nil {
		t.Fatal("accepted unsupported UDP listen address")
	}
}
