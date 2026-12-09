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

func TestLoadConfigVersion2ResolvesStorageAndDefaultsRegistration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.json")
	content := `{"config_version":2,"identity":{"keystore_path":"./server.key"},"storage":{"database_path":"./private/accounts.sqlite"}}`
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Storage.DatabasePath != filepath.Join(dir, "private/accounts.sqlite") {
		t.Fatalf("database path = %q", c.Storage.DatabasePath)
	}
	if c.Registration.Mode != "open" {
		t.Fatalf("registration mode = %q", c.Registration.Mode)
	}
}

func TestConfigVersion2RequiresStorageAndValidRegistrationMode(t *testing.T) {
	for _, value := range []struct {
		name string
		cfg  Config
	}{
		{name: "missing database"},
		{name: "invalid mode", cfg: Config{ConfigVersion: 2}},
	} {
		c := value.cfg
		c.ConfigVersion = 2
		c.Identity.KeystorePath = "server.key"
		if value.name == "invalid mode" {
			c.Storage.DatabasePath = "accounts.sqlite"
			c.Registration.Mode = "sometimes"
		}
		if err := c.Validate(); err == nil {
			t.Errorf("accepted %s", value.name)
		}
	}
	c := Config{ConfigVersion: 1}
	c.Identity.KeystorePath = "server.key"
	c.Storage.DatabasePath = "accounts.sqlite"
	if err := c.Validate(); err == nil {
		t.Fatal("accepted v2 field in v1 config")
	}
}

func TestLoadConfigVersion3ClientAPIDefaultsAndPathResolution(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.json")
	content := `{"config_version":3,"identity":{"keystore_path":"./server.key"},"storage":{"database_path":"./private/accounts.sqlite"}}`
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.ConfigVersion != 3 || c.Storage.DatabasePath != filepath.Join(dir, "private/accounts.sqlite") || c.ClientAPI.ListenAddress != "127.0.0.1:8082" || c.Community.DisplayName != "Acord Community" || c.Messages.MaxBodyBytes != 1<<20 || len(c.Web.AllowedOrigins) != 1 || c.Web.AllowedOrigins[0] != "*" {
		t.Fatalf("unexpected config defaults: %+v", c)
	}
}

func TestConfigVersion3RejectsInvalidClientSettings(t *testing.T) {
	for name, mutate := range map[string]func(*Config){
		"invalid API address": func(c *Config) { c.ClientAPI.ListenAddress = "public" },
		"oversized message":   func(c *Config) { c.Messages.MaxBodyBytes = 17 << 20 },
		"wildcard with origin": func(c *Config) {
			c.Web.AllowedOrigins = []string{"*", "https://example.test"}
		},
		"origin path":          func(c *Config) { c.Web.AllowedOrigins = []string{"https://example.test/path"} },
		"control display name": func(c *Config) { c.Community.DisplayName = "Bad\nName" },
	} {
		t.Run(name, func(t *testing.T) {
			c := Config{ConfigVersion: 3}
			c.Identity.KeystorePath = "server.key"
			c.Storage.DatabasePath = "accounts.sqlite"
			mutate(&c)
			if err := c.Validate(); err == nil {
				t.Fatal("accepted invalid client config")
			}
		})
	}
	legacy := Config{ConfigVersion: 2}
	legacy.Identity.KeystorePath = "server.key"
	legacy.Storage.DatabasePath = "accounts.sqlite"
	legacy.ClientAPI.ListenAddress = "127.0.0.1:8082"
	if err := legacy.Validate(); err == nil {
		t.Fatal("accepted v3 client API fields in config v2")
	}
}

func TestConfigVersion4DefaultsAndValidatesFederationSettings(t *testing.T) {
	c := Config{ConfigVersion: 4}
	c.Identity.KeystorePath = "server.key"
	c.Storage.DatabasePath = "accounts.sqlite"
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if c.Community.FederatedMembership != "open" || c.Network.PeerExchangeEnabled == nil || !*c.Network.PeerExchangeEnabled || c.Network.AutoConnectDiscoveredPeers == nil || !*c.Network.AutoConnectDiscoveredPeers || c.Network.AllowPrivatePeerRoutes {
		t.Fatalf("unexpected config v4 defaults: %+v", c)
	}
	closed, off, on := false, false, true
	c = Config{ConfigVersion: 4}
	c.Identity.KeystorePath = "server.key"
	c.Storage.DatabasePath = "accounts.sqlite"
	c.Community.FederatedMembership = "closed"
	c.Network.PeerExchangeEnabled = &off
	c.Network.AutoConnectDiscoveredPeers = &closed
	if err := c.Validate(); err != nil {
		t.Fatalf("valid disabled federation controls: %v", err)
	}
	c.Network.AutoConnectDiscoveredPeers = &on
	if err := c.Validate(); err == nil {
		t.Fatal("allowed automatic dialing while peer exchange is disabled")
	}
	c.Network.PeerExchangeEnabled = nil
	c.Network.AutoConnectDiscoveredPeers = nil
	c.Community.FederatedMembership = "sometimes"
	if err := c.Validate(); err == nil {
		t.Fatal("accepted invalid federated membership policy")
	}
}

func TestConfigV4FieldsAreRejectedInV3(t *testing.T) {
	c := Config{ConfigVersion: 3}
	c.Identity.KeystorePath = "server.key"
	c.Storage.DatabasePath = "accounts.sqlite"
	c.Network.PeerExchangeEnabled = new(bool)
	if err := c.Validate(); err == nil {
		t.Fatal("accepted v4 peer exchange setting in v3")
	}
}
