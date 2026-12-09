// Package config loads and validates the versioned server configuration contracts.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Lord-Jakub/Acord/internal/identity"
	"github.com/Lord-Jakub/Acord/internal/jsonstrict"
	"github.com/Lord-Jakub/Acord/internal/transportid"
	ma "github.com/multiformats/go-multiaddr"
)

// Config is a validated operator configuration.
type Config struct {
	ConfigVersion int `json:"config_version"`
	Identity      struct {
		KeystorePath string `json:"keystore_path"`
	} `json:"identity"`
	Storage struct {
		DatabasePath string `json:"database_path"`
	} `json:"storage"`
	Registration struct {
		Mode string `json:"mode"`
	} `json:"registration"`
	ClientAPI struct {
		ListenAddress string `json:"listen_address"`
	} `json:"client_api"`
	Community struct {
		DisplayName         string `json:"display_name"`
		FederatedMembership string `json:"federated_membership"`
	} `json:"community"`
	Messages struct {
		MaxBodyBytes int `json:"max_body_bytes"`
	} `json:"messages"`
	Web struct {
		AllowedOrigins []string `json:"allowed_origins"`
	} `json:"web"`
	Network struct {
		ListenMultiaddrs           []string `json:"listen_multiaddrs"`
		BootstrapPeers             []string `json:"bootstrap_peers"`
		PeerStatePath              string   `json:"peer_state_path"`
		PeerExchangeEnabled        *bool    `json:"peer_exchange_enabled"`
		AutoConnectDiscoveredPeers *bool    `json:"auto_connect_discovered_peers"`
		AllowPrivatePeerRoutes     bool     `json:"allow_private_peer_routes"`
		PeerPolicy                 struct {
			AllowlistServerIDs []string     `json:"allowlist_server_ids"`
			DenylistServerIDs  []string     `json:"denylist_server_ids"`
			PinnedPeers        []PinnedPeer `json:"pinned_peers"`
		} `json:"peer_policy"`
	} `json:"network"`
	Health struct {
		ListenAddress string `json:"listen_address"`
	} `json:"health"`
	Logging struct {
		Level string `json:"level"`
	} `json:"logging"`
	ShutdownTimeoutSeconds int `json:"shutdown_timeout_seconds"`
}

// PinnedPeer requires a server ID to use one configured transport Peer ID.
type PinnedPeer struct {
	ServerID string `json:"server_id"`
	PeerID   string `json:"peer_id"`
}

// Load reads, strictly decodes, validates and resolves paths in a supported config.
func Load(path string) (Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	if len(b) > 1<<20 {
		return Config{}, errors.New("config exceeds 1 MiB")
	}
	if err := jsonstrict.Validate(b); err != nil {
		return Config{}, fmt.Errorf("invalid config JSON: %w", err)
	}
	var c Config
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return Config{}, fmt.Errorf("decode config: %w", err)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return Config{}, errors.New("config must contain exactly one JSON object and no trailing data")
	}
	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	base, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return Config{}, err
	}
	resolve := func(p string) string {
		if !filepath.IsAbs(p) {
			p = filepath.Join(base, p)
		}
		return filepath.Clean(p)
	}
	c.Identity.KeystorePath = resolve(c.Identity.KeystorePath)
	if c.ConfigVersion >= 2 {
		c.Storage.DatabasePath = resolve(c.Storage.DatabasePath)
	}
	if c.Network.PeerStatePath == "" {
		c.Network.PeerStatePath = c.Identity.KeystorePath + ".peers.json"
	} else {
		c.Network.PeerStatePath = resolve(c.Network.PeerStatePath)
	}
	return c, nil
}

// Validate applies v1 defaults and checks all configured values.
func (c *Config) Validate() error {
	if c.ConfigVersion != 1 && c.ConfigVersion != 2 && c.ConfigVersion != 3 && c.ConfigVersion != 4 {
		return errors.New("config_version must equal 1, 2, 3, or 4")
	}
	if strings.TrimSpace(c.Identity.KeystorePath) == "" {
		return errors.New("identity.keystore_path is required")
	}
	if c.ConfigVersion == 1 {
		if c.Storage.DatabasePath != "" || c.Registration.Mode != "" {
			return errors.New("storage and registration fields require config_version 2")
		}
	} else {
		if strings.TrimSpace(c.Storage.DatabasePath) == "" {
			return errors.New("storage.database_path is required for config_version 2")
		}
		if c.Registration.Mode == "" {
			c.Registration.Mode = "open"
		}
		if c.Registration.Mode != "open" && c.Registration.Mode != "closed" {
			return errors.New("registration.mode must be open or closed")
		}
	}
	if c.ConfigVersion < 3 {
		if c.ClientAPI.ListenAddress != "" || c.Community.DisplayName != "" || c.Community.FederatedMembership != "" || c.Messages.MaxBodyBytes != 0 || c.Web.AllowedOrigins != nil {
			return errors.New("client_api, community, messages, and web fields require config_version 3")
		}
	} else {
		if c.ClientAPI.ListenAddress == "" {
			c.ClientAPI.ListenAddress = "127.0.0.1:8082"
		}
		host, port, err := net.SplitHostPort(c.ClientAPI.ListenAddress)
		if err != nil || host == "" {
			return errors.New("client_api.listen_address must be host:port")
		}
		portNumber, err := strconv.Atoi(port)
		if err != nil || portNumber < 0 || portNumber > 65535 {
			return errors.New("client_api.listen_address port must be between 0 and 65535")
		}
		if c.Community.DisplayName == "" {
			c.Community.DisplayName = "Acord Community"
		}
		if !utf8.ValidString(c.Community.DisplayName) || len(c.Community.DisplayName) > 128 || hasControl(c.Community.DisplayName) {
			return errors.New("community.display_name must be 1 through 128 UTF-8 bytes without control characters")
		}
		if c.Messages.MaxBodyBytes == 0 {
			c.Messages.MaxBodyBytes = 1 << 20
		}
		if c.Messages.MaxBodyBytes < 1 || c.Messages.MaxBodyBytes > 16<<20 {
			return errors.New("messages.max_body_bytes must be between 1 and 16 MiB")
		}
		if c.Web.AllowedOrigins == nil {
			c.Web.AllowedOrigins = []string{"*"}
		}
		if len(c.Web.AllowedOrigins) < 1 || len(c.Web.AllowedOrigins) > 128 {
			return errors.New("web.allowed_origins must contain 1 through 128 origins")
		}
		if err := validateOrigins(c.Web.AllowedOrigins); err != nil {
			return err
		}
	}
	if c.ConfigVersion < 4 {
		if c.Network.PeerExchangeEnabled != nil || c.Network.AutoConnectDiscoveredPeers != nil || c.Network.AllowPrivatePeerRoutes {
			return errors.New("peer exchange settings require config_version 4")
		}
	} else {
		if c.Community.FederatedMembership == "" {
			c.Community.FederatedMembership = "open"
		}
		if c.Community.FederatedMembership != "open" && c.Community.FederatedMembership != "closed" {
			return errors.New("community.federated_membership must be open or closed")
		}
		if c.Network.PeerExchangeEnabled == nil {
			v := true
			c.Network.PeerExchangeEnabled = &v
		}
		if c.Network.AutoConnectDiscoveredPeers == nil {
			v := true
			c.Network.AutoConnectDiscoveredPeers = &v
		}
		if !*c.Network.PeerExchangeEnabled && *c.Network.AutoConnectDiscoveredPeers {
			return errors.New("network.auto_connect_discovered_peers must be false when peer exchange is disabled")
		}
	}
	if c.Network.ListenMultiaddrs == nil {
		c.Network.ListenMultiaddrs = []string{"/ip4/127.0.0.1/tcp/0"}
	}
	if len(c.Network.ListenMultiaddrs) < 1 || len(c.Network.ListenMultiaddrs) > 16 {
		return errors.New("network.listen_multiaddrs must contain 1 through 16 addresses")
	}
	if err := uniqueStrings(c.Network.ListenMultiaddrs, "listen address"); err != nil {
		return err
	}
	for _, s := range c.Network.ListenMultiaddrs {
		if _, err := parseTCPAddress(s, false); err != nil {
			return fmt.Errorf("invalid listen address %q: %w", s, err)
		}
	}
	if len(c.Network.BootstrapPeers) > 64 {
		return errors.New("too many bootstrap peers")
	}
	if err := uniqueStrings(c.Network.BootstrapPeers, "bootstrap peer"); err != nil {
		return err
	}
	for _, s := range c.Network.BootstrapPeers {
		if _, err := parseTCPAddress(s, true); err != nil {
			return fmt.Errorf("invalid bootstrap peer %q: %w", s, err)
		}
	}
	if c.Health.ListenAddress == "" {
		c.Health.ListenAddress = "127.0.0.1:8081"
	}
	host, port, err := net.SplitHostPort(c.Health.ListenAddress)
	if err != nil {
		return fmt.Errorf("invalid health.listen_address: %w", err)
	}
	if host != "127.0.0.1" && host != "::1" {
		return errors.New("health listener must bind to IPv4 or IPv6 loopback")
	}
	pn, err := strconv.Atoi(port)
	if err != nil || pn < 0 || pn > 65535 {
		return errors.New("health port must be between 0 and 65535")
	}
	if c.Logging.Level == "" {
		c.Logging.Level = "info"
	}
	switch c.Logging.Level {
	case "debug", "info", "warn", "error":
	default:
		return errors.New("logging.level must be debug, info, warn, or error")
	}
	if c.ShutdownTimeoutSeconds == 0 {
		c.ShutdownTimeoutSeconds = 10
	}
	if c.ShutdownTimeoutSeconds < 1 || c.ShutdownTimeoutSeconds > 120 {
		return errors.New("shutdown_timeout_seconds must be 1 through 120")
	}
	for name, ids := range map[string][]string{"allowlist": c.Network.PeerPolicy.AllowlistServerIDs, "denylist": c.Network.PeerPolicy.DenylistServerIDs} {
		if len(ids) > 10000 {
			return fmt.Errorf("%s exceeds 10,000 IDs", name)
		}
		if err := uniqueStrings(ids, name+" server ID"); err != nil {
			return err
		}
		for _, id := range ids {
			if err := identity.ValidateServerID(id); err != nil {
				return fmt.Errorf("invalid %s server ID %q", name, id)
			}
		}
	}
	if len(c.Network.PeerPolicy.PinnedPeers) > 10000 {
		return errors.New("pinned_peers exceeds 10,000 entries")
	}
	seen := map[string]bool{}
	for _, p := range c.Network.PeerPolicy.PinnedPeers {
		if err := identity.ValidateServerID(p.ServerID); err != nil {
			return fmt.Errorf("invalid pinned server ID %q", p.ServerID)
		}
		if _, _, err := transportid.CanonicalLibp2pPeerID(p.PeerID); err != nil {
			return fmt.Errorf("invalid canonical pinned Peer ID %q", p.PeerID)
		}
		if seen[p.ServerID] {
			return fmt.Errorf("duplicate pinned server ID %q", p.ServerID)
		}
		seen[p.ServerID] = true
	}
	return nil
}

func hasControl(value string) bool {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func validateOrigins(origins []string) error {
	seen := make(map[string]bool, len(origins))
	for _, origin := range origins {
		if origin == "*" {
			if len(origins) != 1 {
				return errors.New("web.allowed_origins wildcard must be the sole entry")
			}
			continue
		}
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("invalid web origin %q", origin)
		}
		if seen[origin] {
			return fmt.Errorf("duplicate web origin %q", origin)
		}
		seen[origin] = true
	}
	return nil
}

func uniqueStrings(v []string, what string) error {
	m := map[string]bool{}
	for _, s := range v {
		if m[s] {
			return fmt.Errorf("duplicate %s %q", what, s)
		}
		m[s] = true
	}
	return nil
}

func parseTCPAddress(s string, withPeer bool) (ma.Multiaddr, error) {
	a, err := ma.NewMultiaddr(s)
	if err != nil {
		return nil, err
	}
	parts := ma.Split(a)
	want := 2
	if withPeer {
		want = 3
	}
	if len(parts) != want {
		return nil, errors.New("only literal IP/TCP multiaddresses are supported")
	}
	if _, err := parts[0].ValueForProtocol(ma.P_IP4); err == nil {
		v, _ := parts[0].ValueForProtocol(ma.P_IP4)
		if net.ParseIP(v) == nil {
			return nil, errors.New("invalid IPv4 literal")
		}
	} else if v, e := parts[0].ValueForProtocol(ma.P_IP6); e == nil {
		if net.ParseIP(v) == nil {
			return nil, errors.New("invalid IPv6 literal")
		}
	} else {
		return nil, errors.New("address must begin with ip4 or ip6")
	}
	if _, err := parts[1].ValueForProtocol(ma.P_TCP); err != nil {
		return nil, errors.New("address must use TCP")
	}
	port, _ := parts[1].ValueForProtocol(ma.P_TCP)
	n, _ := strconv.Atoi(port)
	if n < 0 || n > 65535 || (withPeer && n == 0) {
		return nil, errors.New("invalid TCP port")
	}
	if withPeer {
		v, err := parts[2].ValueForProtocol(ma.P_P2P)
		if err != nil {
			return nil, errors.New("bootstrap address must end in /p2p/<PeerID>")
		}
		if _, _, err := transportid.CanonicalLibp2pPeerID(v); err != nil {
			return nil, errors.New("bootstrap Peer ID is not canonical")
		}
	}
	return a, nil
}
