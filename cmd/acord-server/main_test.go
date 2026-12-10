package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	sqliteadapter "github.com/Lord-Jakub/Acord/internal/adapters/storage/sqlite"
	"github.com/Lord-Jakub/Acord/internal/config"
	"github.com/Lord-Jakub/Acord/internal/identity"
	"github.com/Lord-Jakub/Acord/internal/useraccount"
	"github.com/Lord-Jakub/Acord/internal/useridentity"
)

func TestHealthContract(t *testing.T) {
	state := &healthState{}
	for _, tc := range []struct {
		method, path string
		status       int
		body         string
	}{{"GET", "/healthz", 200, `{"status":"ok"}`}, {"GET", "/readyz", 503, `{"status":"not_ready"}`}, {"POST", "/healthz", 405, ""}, {"GET", "/missing", 404, ""}} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		state.ServeHTTP(rec, req)
		if rec.Code != tc.status || rec.Body.String() != tc.body {
			t.Fatalf("%s %s => %d %q", tc.method, tc.path, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("cache policy missing")
		}
		if rec.Header().Get("Content-Type") != "application/json; charset=utf-8" {
			t.Fatal("content type missing")
		}
	}
	state.ready.Store(true)
	rec := httptest.NewRecorder()
	state.ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
	if rec.Code != 200 || rec.Body.String() != `{"status":"ready"}` {
		t.Fatal("ready response incorrect")
	}
	state.shutting.Store(true)
	rec = httptest.NewRecorder()
	state.ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Code != 503 || rec.Body.String() != `{"status":"shutting_down"}` {
		t.Fatal("shutdown response incorrect")
	}
	rec = httptest.NewRecorder()
	state.ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
	if rec.Code != 503 || rec.Body.String() != `{"status":"not_ready"}` {
		t.Fatal("readiness remained true during shutdown")
	}
}

func TestServerProcessHelper(t *testing.T) {
	if os.Getenv("ACORD_SERVER_HELPER") != "1" {
		return
	}
	err := serve(os.Getenv("ACORD_TEST_CONFIG"), os.Getenv("ACORD_TEST_PASSFILE"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func TestServerStartsReadyAndShutsDownOnSignal(t *testing.T) {
	dir := t.TempDir()
	pass := []byte("process-test-passphrase")
	root := make([]byte, 32)
	host := make([]byte, 32)
	if _, err := rand.Read(root); err != nil {
		t.Fatal(err)
	}
	if _, err := rand.Read(host); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(dir, "server.key")
	if err := identity.WriteKeystore(keyPath, identity.Secrets{RootSeed: root, HostSeed: host}, pass, true); err != nil {
		t.Fatal(err)
	}
	passPath := filepath.Join(dir, "server.pass")
	if err := os.WriteFile(passPath, pass, 0600); err != nil {
		t.Fatal(err)
	}
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	healthAddr := probe.Addr().String()
	_ = probe.Close()
	apiProbe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	apiAddr := apiProbe.Addr().String()
	_ = apiProbe.Close()
	configPath := filepath.Join(dir, "server.json")
	databasePath := filepath.Join(dir, "private", "accounts.sqlite")
	peerStatePath := keyPath + ".peers.json"
	if err := os.WriteFile(peerStatePath, []byte(`{"format_version":1,"bindings":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := map[string]any{"config_version": 4, "identity": map[string]any{"keystore_path": keyPath},
		"storage": map[string]any{"database_path": databasePath}, "registration": map[string]any{"mode": "open"},
		"client_api": map[string]any{"listen_address": apiAddr},
		"network":    map[string]any{"listen_multiaddrs": []string{"/ip4/127.0.0.1/tcp/0"}, "bootstrap_peers": []string{}, "peer_state_path": peerStatePath},
		"health":     map[string]any{"listen_address": healthAddr}}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(executable, "-test.run=^TestServerProcessHelper$")
	cmd.Env = append(os.Environ(), "ACORD_SERVER_HELPER=1", "ACORD_TEST_CONFIG="+configPath, "ACORD_TEST_PASSFILE="+passPath)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	baseURL := "http://" + healthAddr
	deadline := time.Now().Add(10 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		resp, e := http.Get(baseURL + "/readyz")
		if e == nil {
			body := make([]byte, 128)
			n, _ := resp.Body.Read(body)
			resp.Body.Close()
			if resp.StatusCode == 200 && strings.Contains(string(body[:n]), `"ready"`) {
				ready = true
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !ready {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("server never became ready; output: %s", output.String())
	}
	peerState, err := os.ReadFile(peerStatePath)
	if err != nil {
		t.Fatal(err)
	}
	var persistedState struct {
		FormatVersion       int   `json:"format_version"`
		Bindings            []any `json:"bindings"`
		DescriptorHighwater []any `json:"descriptor_highwater"`
		Descriptors         []any `json:"descriptors"`
	}
	if err := json.Unmarshal(peerState, &persistedState); err != nil {
		t.Fatal(err)
	}
	if persistedState.FormatVersion != 2 || persistedState.Bindings == nil || persistedState.DescriptorHighwater == nil || persistedState.Descriptors == nil {
		t.Fatalf("v4 startup did not complete peer-state migration before readiness: %s", peerState)
	}
	if !strings.Contains(output.String(), `"msg":"Client API listening on 127.0.0.1:`) || !strings.Contains(output.String(), `"ip":"127.0.0.1","port":"`) {
		t.Fatalf("server did not report the client API IP and port: %s", output.String())
	}
	apiResponse, err := http.Get("http://" + apiAddr + "/api/v1/server")
	if err != nil {
		t.Fatal("client API was not reachable after readiness", err, output.String())
	}
	_ = apiResponse.Body.Close()
	if apiResponse.StatusCode != http.StatusOK {
		t.Fatalf("client API status = %d", apiResponse.StatusCode)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("server exit: %v; output: %s", err, output.String())
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("server did not stop after SIGTERM")
	}
	if !strings.Contains(output.String(), "server_id") || !strings.Contains(output.String(), "peer_id") {
		t.Fatalf("startup identity log missing: %s", output.String())
	}
	if info, err := os.Stat(databasePath); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("user database file mode/stat = %v, %v", info, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", baseURL+"/healthz", nil)
	if resp, err := http.DefaultClient.Do(req); err == nil {
		resp.Body.Close()
		t.Fatal("health listener remained open after shutdown")
	}
}

func TestOptionParserRejectsDuplicatesAndUnknown(t *testing.T) {
	allowed := map[string]bool{"--config": true}
	if _, _, err := parseOptions([]string{"--config", "a", "--config", "b"}, allowed); err == nil {
		t.Fatal("duplicate option accepted")
	}
	if _, _, err := parseOptions([]string{"--unknown", "x"}, allowed); err == nil {
		t.Fatal("unknown option accepted")
	}
}

func TestCommandExitCodesForSyntaxAndNoninteractiveIdentity(t *testing.T) {
	if got := run([]string{"--help"}); got != 0 {
		t.Fatalf("help exit code = %d", got)
	}
	if got := run([]string{"unknown"}); got != 2 {
		t.Fatalf("unknown command exit code = %d", got)
	}
	if got := run([]string{"run"}); got != 2 {
		t.Fatalf("missing config exit code = %d", got)
	}
	if got := run([]string{"database", "backup", "--help"}); got != 0 {
		t.Fatalf("database backup help exit code = %d", got)
	}
	if got := run([]string{"database", "backup", "--config", "config.json"}); got != 2 {
		t.Fatalf("database backup missing destination exit code = %d", got)
	}
	if got := run([]string{"identity", "init", "--keystore", filepath.Join(t.TempDir(), "server.key")}); got != 2 {
		t.Fatalf("noninteractive identity init exit code = %d", got)
	}
}

func TestDatabaseBackupCommandAndOfflineLock(t *testing.T) {
	node := newProcessNode(t, t.TempDir(), "backup", nil)
	cfg, err := config.Load(node.config)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	store, err := sqliteadapter.Open(ctx, cfg.Storage.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	user, _, err := useridentity.New()
	if err != nil {
		t.Fatal(err)
	}
	defer user.Destroy()
	account := useraccount.Account{UserID: user.UserID(), RootPublicKey: user.PublicKey(), HomeServerID: node.serverID,
		Username: "backup_user", RegisteredAt: 1, ProfileUpdatedAt: 1, Status: useraccount.Active}
	if err := store.Create(ctx, account); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	backupDir := t.TempDir()
	if err := os.Chmod(backupDir, 0700); err != nil {
		t.Fatal(err)
	}
	backupPath := filepath.Join(backupDir, "backup.sqlite")
	if got := run([]string{"database", "backup", "--config", node.config, "--destination", backupPath}); got != 0 {
		t.Fatalf("database backup command exit code = %d", got)
	}
	info, err := os.Stat(backupPath)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("backup file mode/stat = %v, %v", info, err)
	}
	backup, err := sqliteadapter.Open(ctx, backupPath)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := backup.GetByUserID(ctx, user.UserID()); err != nil || got.Username != account.Username {
		t.Fatalf("restored backup account = %#v, %v", got, err)
	}
	if err := backup.Close(); err != nil {
		t.Fatal(err)
	}
	if err := databaseBackup(node.config, backupPath); !errors.Is(err, os.ErrExist) {
		t.Fatalf("existing backup destination was not protected: %v", err)
	}

	locked, err := sqliteadapter.Open(ctx, cfg.Storage.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer locked.Close()
	if err := databaseBackup(node.config, filepath.Join(t.TempDir(), "should-not-exist.sqlite")); err == nil || !strings.Contains(err.Error(), "stop the server first") {
		t.Fatalf("backup did not reject a database held by the server: %v", err)
	}
}

func TestPassphraseFileRequirements(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secret")
	if err := os.WriteFile(path, []byte("valid passphrase"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := readPassphraseFile(path); err != nil || string(got) != "valid passphrase" {
		t.Fatalf("valid secret file: %q %v", got, err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := readPassphraseFile(path); err == nil {
		t.Fatal("group-readable secret file accepted")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("has newline\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readPassphraseFile(path); err == nil {
		t.Fatal("newline-terminated secret file accepted")
	}
	symlink := filepath.Join(dir, "secret-link")
	if err := os.Symlink(path, symlink); err != nil {
		t.Fatal(err)
	}
	if _, err := readPassphraseFile(symlink); err == nil {
		t.Fatal("secret symlink accepted")
	}
}

func TestBootstrapHandshakeRetryClassification(t *testing.T) {
	for _, tc := range []struct {
		message   string
		permanent bool
	}{
		{"remote rejected handshake with code 1", true},
		{"remote rejected handshake with code 5", true},
		{"remote rejected handshake with code 6", false},
		{"remote rejected handshake with code 7", false},
		{"i/o timeout", false},
		{"protocol not supported", true},
		{"identity binding signature invalid", true},
	} {
		t.Run(tc.message, func(t *testing.T) {
			if got := permanentHandshakeError(fmt.Errorf("%s", tc.message)); got != tc.permanent {
				t.Fatalf("permanentHandshakeError = %v, want %v", got, tc.permanent)
			}
		})
	}
}
