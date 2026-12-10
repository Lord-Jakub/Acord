package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	crand "crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	mrand "math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	libp2padapter "github.com/Lord-Jakub/Acord/internal/adapters/network/libp2p"
	sqliteadapter "github.com/Lord-Jakub/Acord/internal/adapters/storage/sqlite"
	"github.com/Lord-Jakub/Acord/internal/avatar"
	"github.com/Lord-Jakub/Acord/internal/clientapi"
	"github.com/Lord-Jakub/Acord/internal/community"
	"github.com/Lord-Jakub/Acord/internal/config"
	"github.com/Lord-Jakub/Acord/internal/federation"
	"github.com/Lord-Jakub/Acord/internal/identity"
	"github.com/Lord-Jakub/Acord/internal/messaging"
	"github.com/Lord-Jakub/Acord/internal/peerproto"
	"github.com/Lord-Jakub/Acord/internal/peerstate"
	"github.com/Lord-Jakub/Acord/internal/securefile"
	"github.com/Lord-Jakub/Acord/internal/serverdescriptor"
	"github.com/Lord-Jakub/Acord/internal/useraccount"
	"github.com/Lord-Jakub/Acord/internal/useridentity"
	libnetwork "github.com/libp2p/go-libp2p/core/network"
	"golang.org/x/term"
)

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		printUsage(os.Stdout)
		return 0
	}
	switch args[0] {
	case "identity":
		if len(args) < 2 {
			return usageError("identity requires init or restore")
		}
		if args[1] == "--help" || args[1] == "-h" {
			fmt.Fprintln(os.Stdout, "Usage: acord-server identity init --keystore PATH\n       acord-server identity restore --keystore PATH")
			return 0
		}
		if args[1] != "init" && args[1] != "restore" {
			return usageError("unknown identity command")
		}
		path, help, err := parseOptions(args[2:], map[string]bool{"--keystore": true})
		if help {
			fmt.Fprintf(os.Stdout, "Usage: acord-server identity %s --keystore PATH\n", args[1])
			return 0
		}
		if err != nil {
			return usageError(err.Error())
		}
		if path["--keystore"] == "" {
			return usageError("--keystore is required")
		}
		if err := identityCommand(args[1], path["--keystore"]); err != nil {
			fmt.Fprintln(os.Stderr, "acord-server:", err)
			if strings.Contains(err.Error(), "require stdin and stdout terminals") {
				return 2
			}
			if errors.Is(err, identity.ErrUnlock) {
				return 3
			}
			if errors.Is(err, os.ErrExist) {
				return 2
			}
			if strings.Contains(err.Error(), "recovery phrase") || strings.Contains(err.Error(), "confirmation") || strings.Contains(err.Error(), "passphrase") {
				return 3
			}
			return 4
		}
		return 0
	case "community":
		if len(args) < 2 || args[1] != "set-owner" {
			return usageError("community requires set-owner")
		}
		values, help, err := parseOptions(args[2:], map[string]bool{"--config": true, "--user-id": true})
		if help {
			fmt.Fprintln(os.Stdout, "Usage: acord-server community set-owner --config PATH --user-id ID")
			return 0
		}
		if err != nil {
			return usageError(err.Error())
		}
		if values["--config"] == "" || values["--user-id"] == "" {
			return usageError("--config and --user-id are required")
		}
		if err := communitySetOwner(values["--config"], values["--user-id"]); err != nil {
			fmt.Fprintln(os.Stderr, "acord-server:", err)
			var code exitError
			if errors.As(err, &code) {
				return code.code
			}
			return 4
		}
		return 0
	case "database":
		if len(args) < 2 || args[1] != "backup" {
			return usageError("database requires backup")
		}
		values, help, err := parseOptions(args[2:], map[string]bool{"--config": true, "--destination": true})
		if help {
			fmt.Fprintln(os.Stdout, "Usage: acord-server database backup --config PATH --destination PATH")
			return 0
		}
		if err != nil {
			return usageError(err.Error())
		}
		if values["--config"] == "" || values["--destination"] == "" {
			return usageError("--config and --destination are required")
		}
		if err := databaseBackup(values["--config"], values["--destination"]); err != nil {
			fmt.Fprintln(os.Stderr, "acord-server:", err)
			var code exitError
			if errors.As(err, &code) {
				return code.code
			}
			return 4
		}
		fmt.Fprintf(os.Stdout, "Database backup created: %s\n", values["--destination"])
		return 0
	case "run":
		if len(args) > 1 && (args[1] == "--help" || args[1] == "-h") {
			fmt.Fprintln(os.Stdout, "Usage: acord-server run --config PATH [--identity-passphrase-file PATH]")
			return 0
		}
		values, help, err := parseOptions(args[1:], map[string]bool{"--config": true, "--identity-passphrase-file": true})
		if help {
			fmt.Fprintln(os.Stdout, "Usage: acord-server run --config PATH [--identity-passphrase-file PATH]")
			return 0
		}
		if err != nil {
			return usageError(err.Error())
		}
		if values["--config"] == "" {
			return usageError("--config is required")
		}
		if err := serve(values["--config"], values["--identity-passphrase-file"]); err != nil {
			fmt.Fprintln(os.Stderr, "acord-server:", err)
			var code exitError
			if errors.As(err, &code) {
				return code.code
			}
			return 4
		}
		return 0
	default:
		return usageError("unknown command")
	}
}

type exitError struct {
	code    int
	message string
}

func (e exitError) Error() string { return e.message }
func usageError(message string) int {
	fmt.Fprintln(os.Stderr, "acord-server:", message)
	printUsage(os.Stderr)
	return 2
}
func printUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: acord-server <command> [options]\n\nCommands:\n  identity init --keystore PATH\n  identity restore --keystore PATH\n  community set-owner --config PATH --user-id ID\n  database backup --config PATH --destination PATH\n  run --config PATH [--identity-passphrase-file PATH]")
}

func databaseBackup(configPath, destination string) (result error) {
	cfg, err := config.Load(configPath)
	if err != nil {
		return exitError{2, err.Error()}
	}
	if cfg.ConfigVersion < 2 {
		return exitError{2, "database backup requires config version 2 or later"}
	}
	info, err := os.Stat(cfg.Storage.DatabasePath)
	if err != nil {
		return fmt.Errorf("inspect user database: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("user database is not a regular file")
	}
	store, err := sqliteadapter.Open(context.Background(), cfg.Storage.DatabasePath)
	if err != nil {
		return fmt.Errorf("open user database (stop the server first): %w", err)
	}
	defer func() {
		result = errors.Join(result, store.Close())
	}()
	if err := store.Backup(context.Background(), destination); err != nil {
		return fmt.Errorf("create database backup: %w", err)
	}
	return nil
}

func communitySetOwner(configPath, userID string) error {
	if err := useridentity.ValidateUserID(userID); err != nil {
		return fmt.Errorf("invalid user ID: %w", err)
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		return exitError{2, err.Error()}
	}
	if cfg.ConfigVersion < 3 {
		return exitError{2, "community owner command requires config version 3"}
	}
	store, err := sqliteadapter.Open(context.Background(), cfg.Storage.DatabasePath)
	if err != nil {
		return fmt.Errorf("open user database (stop the server first): %w", err)
	}
	defer store.Close()
	communityID, err := store.ClaimCommunityOwner(context.Background(), userID)
	if err != nil {
		return fmt.Errorf("claim community owner: %w", err)
	}
	fmt.Fprintf(os.Stdout, "Community owner set: %s %s\n", communityID, userID)
	return nil
}

func parseOptions(args []string, allowed map[string]bool) (map[string]string, bool, error) {
	values := map[string]string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--help" || arg == "-h" {
			return values, true, nil
		}
		if !allowed[arg] {
			return nil, false, fmt.Errorf("unknown option %q", arg)
		}
		if _, ok := values[arg]; ok {
			return nil, false, fmt.Errorf("duplicate option %q", arg)
		}
		if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
			return nil, false, fmt.Errorf("option %q requires a value", arg)
		}
		i++
		values[arg] = args[i]
	}
	return values, false, nil
}

func identityCommand(command, path string) error {
	if !identity.IsInteractive() {
		return errors.New("identity init and restore require stdin and stdout terminals")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	path = abs
	lock, err := securefile.AcquireLock(path + ".lock")
	if err != nil {
		return fmt.Errorf("lock keystore: %w", err)
	}
	defer lock.Close()
	if _, err := os.Lstat(path); err == nil {
		return os.ErrExist
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect keystore path: %w", err)
	}
	var phrase string
	var rootSeed []byte
	var floor uint64
	if command == "init" {
		phrase, err = identity.NewRecoveryPhrase()
	} else {
		phrase, err = identity.PromptPhrase()
	}
	if err != nil {
		return err
	}
	rootSeed, err = identity.DeriveRootSeed(phrase)
	if err != nil {
		return fmt.Errorf("recovery phrase: %w", err)
	}
	defer clear(rootSeed)
	if command == "init" {
		for i, w := range strings.Split(phrase, " ") {
			fmt.Fprintf(os.Stdout, "%2d. %s\n", i+1, w)
		}
		if err := identity.ConfirmWords(phrase); err != nil {
			return err
		}
	} else {
		floor = uint64(time.Now().Unix())
	}
	pass1, err := identity.PromptSecret("Keystore passphrase: ")
	if err != nil {
		return fmt.Errorf("passphrase: %w", err)
	}
	defer clear(pass1)
	pass2, err := identity.PromptSecret("Confirm passphrase: ")
	if err != nil {
		return fmt.Errorf("passphrase: %w", err)
	}
	if !equal(pass1, pass2) {
		clear(pass2)
		return errors.New("passphrases do not match")
	}
	defer clear(pass2)
	if len(pass1) == 0 || !utf8Valid(pass1) {
		return errors.New("passphrase must be non-empty UTF-8")
	}
	hostSeed := make([]byte, 32)
	defer clear(hostSeed)
	if _, err := io.ReadFull(crand.Reader, hostSeed); err != nil {
		return fmt.Errorf("generate host key seed: %w", err)
	}
	secrets := identity.Secrets{RootSeed: rootSeed, HostSeed: hostSeed, SequenceFloor: floor}
	if err := identity.WriteKeystore(path, secrets, pass1, true); err != nil {
		return err
	}
	rootKey := ed25519.NewKeyFromSeed(rootSeed)
	rootPub := append(ed25519.PublicKey(nil), rootKey.Public().(ed25519.PublicKey)...)
	clear(rootKey)
	sid, _ := identity.ServerID(rootPub)
	if command == "init" {
		fmt.Fprintf(os.Stdout, "Server ID: %s\nKeystore: %s\n", sid, path)
	} else {
		pid, err := libp2padapter.PeerIDFromSeed(hostSeed)
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stdout, "Restored server ID: %s\nNew Peer ID: %s\nKeystore: %s\n", sid, pid, path)
	}
	clear(rootSeed)
	clear(hostSeed)
	return nil
}

func utf8Valid(b []byte) bool { return utf8.Valid(b) }
func equal(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var x byte
	for i := range a {
		x |= a[i] ^ b[i]
	}
	return x == 0
}

type healthState struct {
	ready    atomic.Bool
	shutting atomic.Bool
}

func (h *healthState) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.URL.Path != "/healthz" && r.URL.Path != "/readyz" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Method != "GET" {
		w.Header().Set("Allow", "GET")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Path == "/healthz" {
		if h.shutting.Load() {
			w.WriteHeader(503)
			_, _ = io.WriteString(w, "{\"status\":\"shutting_down\"}")
		} else {
			_, _ = io.WriteString(w, "{\"status\":\"ok\"}")
		}
		return
	}
	if h.ready.Load() && !h.shutting.Load() {
		_, _ = io.WriteString(w, "{\"status\":\"ready\"}")
	} else {
		w.WriteHeader(503)
		_, _ = io.WriteString(w, "{\"status\":\"not_ready\"}")
	}
}

func serve(configPath, passFile string) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return exitError{2, err.Error()}
	}
	logger := newLogger(cfg.Logging.Level)
	slog.SetDefault(logger)
	healthListener, err := net.Listen("tcp", cfg.Health.ListenAddress)
	if err != nil {
		return exitError{4, fmt.Sprintf("bind health listener: %v", err)}
	}
	state := &healthState{}
	httpServer := &http.Server{Handler: state, ReadHeaderTimeout: 2 * time.Second}
	healthErr := make(chan error, 1)
	go func() { healthErr <- httpServer.Serve(healthListener) }()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	var pass []byte
	if passFile != "" {
		pass, err = readPassphraseFile(passFile)
		if err != nil {
			_ = healthListener.Close()
			return exitError{3, err.Error()}
		}
	} else {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			_ = healthListener.Close()
			return exitError{3, "stdin is not a terminal; provide --identity-passphrase-file"}
		}
		pass, err = identity.PromptSecret("Keystore passphrase: ")
		if err != nil {
			_ = healthListener.Close()
			return exitError{3, err.Error()}
		}
	}
	defer clear(pass)
	keyLock, err := securefile.AcquireLock(cfg.Identity.KeystorePath + ".lock")
	if err != nil {
		_ = healthListener.Close()
		return exitError{4, fmt.Sprintf("lock keystore: %v", err)}
	}
	defer keyLock.Close()
	secrets, err := identity.ReadKeystore(cfg.Identity.KeystorePath, pass)
	if err != nil {
		_ = healthListener.Close()
		if errors.Is(err, identity.ErrInvalidKeystore) {
			return exitError{2, err.Error()}
		}
		if errors.Is(err, identity.ErrUnlock) {
			return exitError{3, err.Error()}
		}
		return exitError{4, err.Error()}
	}
	defer clear(secrets.RootSeed)
	defer clear(secrets.HostSeed)
	peerLock, err := securefile.AcquireLock(cfg.Network.PeerStatePath + ".lock")
	if err != nil {
		_ = healthListener.Close()
		return exitError{4, fmt.Sprintf("lock peer state: %v", err)}
	}
	defer peerLock.Close()
	var store *peerstate.Store
	if cfg.ConfigVersion >= 4 {
		store, err = peerstate.OpenV2(cfg.Network.PeerStatePath)
	} else {
		store, err = peerstate.Open(cfg.Network.PeerStatePath)
	}
	if err != nil {
		_ = healthListener.Close()
		return exitError{2, err.Error()}
	}
	var apiHTTP *http.Server
	var apiErr chan error
	var clientAPIHandler http.Handler
	var clientAPI *clientapi.API
	var profileProvider federation.ProfileProvider
	var currentDescriptor serverdescriptor.Descriptor
	var node *libp2padapter.Node
	var policy peerproto.Policy
	var handler *peerproto.Handler
	if cfg.ConfigVersion >= 2 {
		accountStore, err := sqliteadapter.Open(ctx, cfg.Storage.DatabasePath)
		if err != nil {
			_ = healthListener.Close()
			return exitError{4, fmt.Sprintf("initialize user database: %v", err)}
		}
		registrationOpen := cfg.Registration.Mode == "open"
		if cfg.ConfigVersion >= 3 {
			if err := accountStore.EnsureCommunity(ctx, cfg.Community.DisplayName); err != nil {
				_ = accountStore.Close()
				_ = healthListener.Close()
				return exitError{4, fmt.Sprintf("initialize community: %v", err)}
			}
		}
		accountService, err := useraccount.NewService(accountStore, secrets.RootSeed, registrationOpen, useraccount.Options{})
		if err != nil {
			_ = accountStore.Close()
			_ = healthListener.Close()
			return exitError{4, fmt.Sprintf("initialize user identity service: %v", err)}
		}
		defer func() {
			accountService.Close()
			if err := accountStore.Close(); err != nil {
				slog.Error("close user database", "error", err)
			}
		}()
		profileProvider = func(profileCtx context.Context, userID string, nonce []byte) ([]byte, []byte, []byte, uint64) {
			account, profileErr := accountService.GetProfile(profileCtx, userID)
			if errors.Is(profileErr, useraccount.ErrNotFound) || profileErr == nil && account.Status != useraccount.Active {
				return nil, nil, nil, 4
			}
			if profileErr != nil {
				return nil, nil, nil, 6
			}
			profile := federation.HomeProfile{HomeServerID: account.HomeServerID, UserID: account.UserID,
				UserRootPublicKey: account.RootPublicKey, Username: account.Username, DisplayName: account.DisplayName, Bio: account.Bio,
				RegisteredAtMS: uint64(account.RegisteredAt) * 1000, ProfileUpdatedAtMS: accountTimestampMillis(account.ProfileUpdatedAt),
				Nonce: append([]byte(nil), nonce...), IssuedAt: uint64(time.Now().Unix()), ExpiresAt: uint64(time.Now().Unix()) + 120}
			var image []byte
			if account.AvatarRef != nil {
				avatar, avatarErr := accountService.GetAvatar(profileCtx, *account.AvatarRef)
				if avatarErr != nil {
					return nil, nil, nil, 6
				}
				profile.AvatarRef = account.AvatarRef
				profile.AvatarMediaType = &avatar.MediaType
				profile.AvatarSHA256 = avatar.Digest
				image = avatar.Bytes
			}
			payload, signature, signErr := federation.SignHomeProfile(profile, secrets.RootSeed)
			if signErr != nil {
				return nil, nil, nil, 8
			}
			return payload, signature, image, 0
		}
		if cfg.ConfigVersion >= 3 {
			communityService, err := community.NewService(accountStore)
			if err != nil {
				_ = healthListener.Close()
				return exitError{4, err.Error()}
			}
			authorizer, err := clientapi.NewAuthorizer(accountStore, communityService)
			if err != nil {
				_ = healthListener.Close()
				return exitError{4, err.Error()}
			}
			messageService, err := messaging.NewService(accountStore, authorizer, cfg.Messages.MaxBodyBytes)
			if err != nil {
				_ = healthListener.Close()
				return exitError{4, err.Error()}
			}
			rootKey := ed25519.NewKeyFromSeed(secrets.RootSeed)
			rootPublic := append([]byte(nil), rootKey[ed25519.SeedSize:]...)
			clear(rootKey)
			serverID, err := identity.ServerID(rootPublic)
			if err != nil {
				_ = healthListener.Close()
				return exitError{4, err.Error()}
			}
			rootPublicForAPI := append(ed25519.PublicKey(nil), rootPublic...)
			clear(rootPublic)
			apiOptions := clientapi.Options{Accounts: accountService, Communities: communityService, Messages: messageService,
				ServerID: serverID, ServerRootPublic: rootPublicForAPI,
				RegistrationMode: cfg.Registration.Mode, MessageMaxBytes: cfg.Messages.MaxBodyBytes, AllowedOrigins: cfg.Web.AllowedOrigins,
				FederatedMembership: cfg.Community.FederatedMembership, RemoteMembers: accountStore,
				CurrentDescriptor: func() ([]byte, []byte) { return currentDescriptor.Payload, currentDescriptor.Signature },
				SignCommunityChallenge: func(payload []byte) []byte {
					key := ed25519.NewKeyFromSeed(secrets.RootSeed)
					defer clear(key)
					return ed25519.Sign(key, payload)
				},
				CommitHomeDescriptor: func(payload, signature []byte, now uint64) error {
					_, err := store.CommitDescriptor(payload, signature, now)
					return err
				},
				FetchHomeProfile: func(fetchCtx context.Context, d serverdescriptor.Descriptor, userID string, nonce []byte) (useraccount.RemoteProfile, error) {
					if node == nil || handler == nil {
						return useraccount.RemoteProfile{}, errors.New("network is not ready")
					}
					if !node.HasAuthenticatedServer(d.ServerID) {
						if err := node.DialDescriptor(fetchCtx, d, cfg.Network.AllowPrivatePeerRoutes, policy, handler); err != nil {
							return useraccount.RemoteProfile{}, fmt.Errorf("dial home descriptor: %w", err)
						}
					}
					peerID, ok := node.PeerIDForServer(d.ServerID)
					if !ok {
						return useraccount.RemoteProfile{}, errors.New("home server has no authenticated live connection")
					}
					stream, remoteID, err := node.OpenFederationStream(fetchCtx, peerID)
					if err != nil {
						return useraccount.RemoteProfile{}, err
					}
					if remoteID != d.ServerID {
						_ = stream.Reset()
						return useraccount.RemoteProfile{}, errors.New("authenticated home identity mismatch")
					}
					response, err := federation.Request(stream, "user.profile.get", []any{userID, nonce})
					if err != nil {
						return useraccount.RemoteProfile{}, err
					}
					items, ok := response.([]any)
					if !ok || len(items) != 3 {
						return useraccount.RemoteProfile{}, &clientapi.HomeProfileInvalidError{Cause: errors.New("malformed home profile response")}
					}
					profileBytes, ok1 := items[0].([]byte)
					signature, ok2 := items[1].([]byte)
					var image []byte
					if items[2] != nil {
						image, ok = items[2].([]byte)
						if !ok {
							return useraccount.RemoteProfile{}, &clientapi.HomeProfileInvalidError{Cause: errors.New("malformed avatar bytes")}
						}
					}
					if !ok1 || !ok2 {
						return useraccount.RemoteProfile{}, &clientapi.HomeProfileInvalidError{Cause: errors.New("malformed profile attestation")}
					}
					profile, err := federation.VerifyHomeProfile(profileBytes, signature, image, d.ServerID, d.RootPublicKey, nonce, time.Now())
					if err != nil {
						return useraccount.RemoteProfile{}, &clientapi.HomeProfileInvalidError{Cause: err}
					}
					if profile.AvatarRef != nil {
						normalized, normErr := avatar.Normalize(profile.Avatar, *profile.AvatarMediaType)
						if normErr != nil || !bytes.Equal(normalized.Bytes, profile.Avatar) {
							return useraccount.RemoteProfile{}, &clientapi.HomeProfileInvalidError{Cause: errors.New("home avatar is not normalized")}
						}
					}
					remote := useraccount.RemoteProfile{UserID: profile.UserID, HomeServerID: profile.HomeServerID, Username: profile.Username, HomeRootPublicKey: profile.HomeRootPublicKey, UserRootPublicKey: profile.UserRootPublicKey,
						DisplayName: profile.DisplayName, Bio: profile.Bio, AvatarRef: profile.AvatarRef, AvatarMediaType: profile.AvatarMediaType, AvatarSHA256: profile.AvatarSHA256, AvatarBytes: profile.Avatar, RegisteredAtMS: int64(profile.RegisteredAtMS), ProfileUpdatedAtMS: int64(profile.ProfileUpdatedAtMS)}
					return remote, nil
				},
			}
			if cfg.ConfigVersion < 4 {
				apiOptions.CommitHomeDescriptor = nil
				apiOptions.FetchHomeProfile = nil
			}
			clientAPI, err = clientapi.New(apiOptions)
			clear(rootPublicForAPI)
			if err != nil {
				_ = healthListener.Close()
				return exitError{4, fmt.Sprintf("initialize client API: %v", err)}
			}
			clientAPIHandler = clientAPI.Handler()
		}
	}
	node, err = libp2padapter.New(secrets.HostSeed)
	if err != nil {
		_ = healthListener.Close()
		return exitError{4, err.Error()}
	}
	peerID := node.PeerID()
	seq, err := nextSequence(ctx, secrets.SequenceFloor)
	if err != nil {
		_ = node.Close()
		_ = healthListener.Close()
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}
	secrets.SequenceFloor = seq
	if err := identity.WriteKeystore(cfg.Identity.KeystorePath, secrets, pass, false); err != nil {
		_ = node.Close()
		_ = healthListener.Close()
		return exitError{4, fmt.Sprintf("persist binding sequence: %v", err)}
	}
	local, err := peerproto.NewLocal(secrets.RootSeed, node.RawPeerID(), time.Unix(int64(seq), 0))
	if err != nil {
		_ = node.Close()
		_ = healthListener.Close()
		return exitError{4, err.Error()}
	}
	policy = buildPolicy(cfg)
	var discoveryQueue *federation.DiscoveryDialQueue
	autoConnectDiscovered := cfg.ConfigVersion >= 4 && cfg.Network.AutoConnectDiscoveredPeers != nil && *cfg.Network.AutoConnectDiscoveredPeers
	if autoConnectDiscovered {
		discoveryQueue = federation.NewDiscoveryDialQueue()
	}
	handler = peerproto.NewHandler(local, policy, store)
	node.InstallHandshake(handler)
	if err := node.Listen(cfg.Network.ListenMultiaddrs); err != nil {
		_ = node.Close()
		_ = healthListener.Close()
		return exitError{4, fmt.Sprintf("bind network listeners: %v", err)}
	}
	if cfg.ConfigVersion >= 4 {
		endpoints := node.Addrs()
		sort.Strings(endpoints)
		now := uint64(time.Now().Unix())
		currentDescriptor, err = serverdescriptor.Create(secrets.RootSeed, seq, now, now+serverdescriptor.MaxValiditySeconds, endpoints, []string{"acord/federation/1"})
		if err != nil {
			_ = node.Close()
			_ = healthListener.Close()
			return exitError{4, fmt.Sprintf("create local server descriptor: %v", err)}
		}
		peerExchangeEnabled := cfg.Network.PeerExchangeEnabled != nil && *cfg.Network.PeerExchangeEnabled
		federationHandler := federation.NewHandler(store, func() (serverdescriptor.Descriptor, bool) { return currentDescriptor, true }, node.AuthenticatedPeers, peerExchangeEnabled)
		federationHandler.SetProfileProvider(profileProvider)
		node.InstallFederation(func(stream libnetwork.Stream, remoteServerID string) {
			if err := federationHandler.Handle(stream, remoteServerID); err != nil {
				slog.Warn("federation request failed", "server_id", remoteServerID, "error", err)
			}
		})
		node.SetAuthenticatedCallback(func(remotePeerID, remoteServerID string) {
			go refreshFederatedPeer(ctx, node, store, remotePeerID, local.ServerID, remoteServerID, peerExchangeEnabled, autoConnectDiscovered, discoveryQueue, logger)
		})
	}
	if clientAPIHandler != nil {
		apiListener, err := net.Listen("tcp", cfg.ClientAPI.ListenAddress)
		if err != nil {
			_ = node.Close()
			_ = healthListener.Close()
			return exitError{4, fmt.Sprintf("bind client API listener: %v", err)}
		}
		listenIP, listenPort, splitErr := net.SplitHostPort(apiListener.Addr().String())
		if splitErr != nil {
			_ = apiListener.Close()
			_ = node.Close()
			_ = healthListener.Close()
			return exitError{4, fmt.Sprintf("format client API listener address: %v", splitErr)}
		}
		slog.Info("Client API listening on "+net.JoinHostPort(listenIP, listenPort), "ip", listenIP, "port", listenPort)
		apiHTTP = &http.Server{Handler: clientAPIHandler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 16 << 10}
		apiErr = make(chan error, 1)
		go func() { apiErr <- apiHTTP.Serve(apiListener) }()
	}
	state.ready.Store(true)
	slog.Info("Acord server started", "server_id", local.ServerID, "peer_id", peerID, "listen_multiaddrs", node.Addrs())
	if discoveryQueue != nil {
		go discoveryQueue.Run(ctx, func(dialCtx context.Context, descriptor serverdescriptor.Descriptor) error {
			if node.HasAuthenticatedServer(descriptor.ServerID) {
				return nil
			}
			if err := node.DialDescriptor(dialCtx, descriptor, cfg.Network.AllowPrivatePeerRoutes, policy, handler); err != nil {
				logger.Warn("discovery dial failed", "server_id", descriptor.ServerID, "error", err)
				return err
			}
			return nil
		})
		for _, cached := range store.CachedDescriptors() {
			payload, payloadErr := base64.RawURLEncoding.DecodeString(cached.PayloadCBOR)
			signature, signatureErr := base64.RawURLEncoding.DecodeString(cached.Signature)
			if payloadErr != nil || signatureErr != nil {
				continue
			}
			descriptor, verifyErr := serverdescriptor.Verify(payload, signature, uint64(time.Now().Unix()))
			if verifyErr == nil && !node.HasAuthenticatedServer(descriptor.ServerID) {
				discoveryQueue.Enqueue(descriptor)
			}
		}
	}
	for _, addr := range cfg.Network.BootstrapPeers {
		go bootstrapLoop(ctx, node, handler, addr, logger)
	}
	runtimeErr := make(chan error, 1)
	go func() {
		runtimeErr <- renewBindings(ctx, handler, node, local, &secrets, pass, cfg.Identity.KeystorePath)
	}()
	select {
	case <-ctx.Done():
	case err := <-healthErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			state.shutting.Store(true)
			state.ready.Store(false)
			_ = node.Close()
			return exitError{4, err.Error()}
		}
	case err := <-runtimeErr:
		if err != nil {
			slog.Error("binding renewal stopped", "error", err)
		}
	case err := <-apiErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			state.shutting.Store(true)
			state.ready.Store(false)
			_ = node.Close()
			return exitError{4, fmt.Sprintf("client API listener stopped: %v", err)}
		}
	}
	state.shutting.Store(true)
	state.ready.Store(false)
	node.RemoveHandshake()
	shutdownCtx, stop := context.WithTimeout(context.Background(), time.Duration(cfg.ShutdownTimeoutSeconds)*time.Second)
	defer stop()
	closeDone := make(chan error, 1)
	go func() { closeDone <- node.Close() }()
	var closeErr error
	select {
	case closeErr = <-closeDone:
	case <-shutdownCtx.Done():
		slog.Warn("shutdown cleanup timed out")
		_ = httpServer.Close()
		return nil
	}
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		slog.Warn("health listener shutdown failed", "error", err)
		_ = httpServer.Close()
	}
	if apiHTTP != nil {
		if err := apiHTTP.Shutdown(shutdownCtx); err != nil {
			slog.Warn("client API shutdown failed", "error", err)
			_ = apiHTTP.Close()
		}
		select {
		case err := <-apiErr:
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				slog.Warn("client API close failed", "error", err)
			}
		case <-shutdownCtx.Done():
			_ = apiHTTP.Close()
		}
	}
	select {
	case err := <-healthErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Warn("health listener close failed", "error", err)
		}
	case <-shutdownCtx.Done():
		slog.Warn("shutdown cleanup timed out")
		_ = httpServer.Close()
	}
	if closeErr != nil {
		slog.Warn("network shutdown returned error", "error", closeErr)
	}
	return nil
}

func accountTimestampMillis(value int64) uint64 {
	if value <= 0 {
		return 0
	}
	// Account registration and text profile edits historically store Unix
	// seconds; avatar replacement stores milliseconds in the same column.
	if value < 100_000_000_000 {
		return uint64(value) * 1000
	}
	return uint64(value)
}

func refreshFederatedPeer(ctx context.Context, node *libp2padapter.Node, store *peerstate.Store, remotePeerID, localServerID, expectedServerID string, peerExchangeEnabled, autoConnect bool, discoveryQueue *federation.DiscoveryDialQueue, logger *slog.Logger) {
	refreshCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	stream, authenticatedID, err := node.OpenFederationStream(refreshCtx, remotePeerID)
	if err != nil {
		logger.Warn("cannot open authenticated federation stream", "peer_id", remotePeerID, "error", err)
		return
	}
	if authenticatedID != expectedServerID {
		_ = stream.Reset()
		logger.Warn("federation identity changed after handshake", "peer_id", remotePeerID)
		return
	}
	response, err := federation.Request(stream, "descriptor.get", nil)
	if err != nil {
		logger.Warn("remote descriptor request failed", "server_id", expectedServerID, "error", err)
		return
	}
	pair, ok := response.([]any)
	if !ok || len(pair) != 2 {
		logger.Warn("remote descriptor response malformed", "server_id", expectedServerID)
		return
	}
	payload, payloadOK := pair[0].([]byte)
	signature, signatureOK := pair[1].([]byte)
	if !payloadOK || !signatureOK {
		logger.Warn("remote descriptor response has invalid types", "server_id", expectedServerID)
		return
	}
	now := uint64(time.Now().Unix())
	descriptor, err := serverdescriptor.Verify(payload, signature, now)
	if err != nil || descriptor.ServerID != expectedServerID {
		logger.Warn("remote descriptor failed verification", "server_id", expectedServerID, "error", err)
		return
	}
	if ok, err := store.CommitDescriptor(payload, signature, now); err != nil || !ok {
		logger.Warn("remote descriptor could not be committed", "server_id", expectedServerID, "error", err)
		return
	}
	if !peerExchangeEnabled {
		return
	}
	stream, authenticatedID, err = node.OpenFederationStream(refreshCtx, remotePeerID)
	if err != nil || authenticatedID != expectedServerID {
		logger.Warn("cannot open peer-list stream", "server_id", expectedServerID, "error", err)
		return
	}
	response, err = federation.Request(stream, "peer.list", []any{uint64(32)})
	if err != nil {
		logger.Warn("peer list request failed", "server_id", expectedServerID, "error", err)
		return
	}
	entries, ok := response.([]any)
	if !ok || len(entries) > 32 {
		logger.Warn("peer list response malformed", "server_id", expectedServerID)
		return
	}
	verified := make([]serverdescriptor.Descriptor, 0, len(entries))
	seen := map[string]bool{expectedServerID: true, localServerID: true}
	for _, entry := range entries {
		item, ok := entry.([]any)
		if !ok || len(item) != 2 {
			logger.Warn("peer list entry malformed", "server_id", expectedServerID)
			return
		}
		p, ok0 := item[0].([]byte)
		sig, ok1 := item[1].([]byte)
		if !ok0 || !ok1 {
			logger.Warn("peer list entry has invalid types", "server_id", expectedServerID)
			return
		}
		d, err := serverdescriptor.Verify(p, sig, now)
		if err != nil || seen[d.ServerID] {
			logger.Warn("peer list descriptor invalid or duplicated", "server_id", expectedServerID, "error", err)
			return
		}
		seen[d.ServerID] = true
		verified = append(verified, d)
	}
	for _, d := range verified {
		if ok, err := store.CommitDescriptor(d.Payload, d.Signature, now); err != nil || !ok {
			logger.Warn("introduced descriptor rejected locally", "server_id", d.ServerID, "error", err)
			continue
		}
		if autoConnect && discoveryQueue != nil && !node.HasAuthenticatedServer(d.ServerID) {
			if !discoveryQueue.Enqueue(d) {
				logger.Debug("discovery candidate already queued or queue is full", "server_id", d.ServerID)
			}
		}
	}
}

func newLogger(level string) *slog.Logger {
	var l slog.Level
	switch level {
	case "debug":
		l = slog.LevelDebug
	case "warn":
		l = slog.LevelWarn
	case "error":
		l = slog.LevelError
	default:
		l = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: l}))
}

func readPassphraseFile(path string) ([]byte, error) {
	b, info, err := securefile.ReadRegularNoFollow(path, 1024)
	if err != nil {
		return nil, fmt.Errorf("read passphrase file: %w", err)
	}
	if info.Size() < 1 || info.Size() > 1024 {
		return nil, errors.New("passphrase file must be 1 through 1,024 bytes")
	}
	if info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("passphrase file grants group or other access")
	}
	if !securefile.OwnedByProcess(info) {
		return nil, errors.New("passphrase file is not owned by the service user")
	}
	if len(b) < 1 || len(b) > 1024 || !utf8Valid(b) || b[len(b)-1] == '\n' || b[len(b)-1] == '\r' {
		return nil, errors.New("invalid passphrase file contents")
	}
	return b, nil
}

func nextSequence(ctx context.Context, floor uint64) (uint64, error) {
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		now := uint64(time.Now().Unix())
		if now > floor {
			return now, nil
		}
		difference := floor - now + 1
		wait := time.Hour
		if difference <= 3600 {
			wait = time.Duration(difference) * time.Second
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return 0, ctx.Err()
		case <-t.C:
		}
	}
}

func buildPolicy(cfg config.Config) peerproto.Policy {
	p := peerproto.Policy{Allowlist: map[string]bool{}, Denylist: map[string]bool{}, Pinned: map[string][]byte{}}
	for _, s := range cfg.Network.PeerPolicy.AllowlistServerIDs {
		p.Allowlist[s] = true
	}
	for _, s := range cfg.Network.PeerPolicy.DenylistServerIDs {
		p.Denylist[s] = true
	}
	for _, x := range cfg.Network.PeerPolicy.PinnedPeers {
		_, id, _ := libp2padapter.CanonicalPeerID(x.PeerID)
		p.Pinned[x.ServerID] = id
	}
	return p
}

func bootstrapLoop(ctx context.Context, node *libp2padapter.Node, handler *peerproto.Handler, address string, logger *slog.Logger) {
	delay := time.Second
	for ctx.Err() == nil {
		attemptCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		peerID, err := node.BootstrapAttempt(attemptCtx, address, handler)
		cancel()
		if err == nil {
			delay = time.Second
			for ctx.Err() == nil && node.Connected(peerID) {
				timer := time.NewTimer(2 * time.Second)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
		} else if permanentHandshakeError(err) {
			logger.Warn("bootstrap handshake permanently rejected", "address", address, "error", err)
			return
		} else {
			logger.Warn("bootstrap connection failed; retrying", "address", address, "error", err)
		}
		wait := time.Duration(float64(delay) * (0.8 + mrand.Float64()*0.4))
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		if delay < 30*time.Second {
			delay *= 2
			if delay > 30*time.Second {
				delay = 30 * time.Second
			}
		}
	}
}

func permanentHandshakeError(err error) bool {
	var code uint64
	for _, prefix := range []string{"remote rejected handshake with code %d", "remote rejected probe with code %d", "remote rejected probe response with code %d"} {
		if _, e := fmt.Sscanf(err.Error(), prefix, &code); e == nil {
			return code < 6
		}
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "signature") || strings.Contains(s, "identity") || strings.Contains(s, "binding") || strings.Contains(s, "capability") || strings.Contains(s, "malformed") || strings.Contains(s, "nonce") || strings.Contains(s, "reject") || strings.Contains(s, "protocol not supported") || strings.Contains(s, "protocols not supported") || strings.Contains(s, "unexpected peer id")
}

func renewBindings(ctx context.Context, handler *peerproto.Handler, node *libp2padapter.Node, local peerproto.LocalIdentity, secrets *identity.Secrets, pass []byte, path string) error {
	ticker := time.NewTicker(12 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			now := uint64(time.Now().Unix())
			if local.Binding.ExpiresAt > now && local.Binding.ExpiresAt-now > 2592000 {
				continue
			}
			seq, err := nextSequence(ctx, secrets.SequenceFloor)
			if err != nil {
				return err
			}
			secrets.SequenceFloor = seq
			if err := identity.WriteKeystore(path, *secrets, pass, false); err != nil {
				return fmt.Errorf("persist renewed binding floor: %w", err)
			}
			local, err = peerproto.NewLocal(secrets.RootSeed, node.RawPeerID(), time.Unix(int64(seq), 0))
			if err != nil {
				return err
			}
			handler.UpdateLocal(local)
			if len(node.Addrs()) == 0 {
				return errors.New("network host has no active listener during binding renewal")
			}
		}
	}
}
