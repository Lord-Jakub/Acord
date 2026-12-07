# Acord Server Identity Keystore v1

- **Status:** Accepted Milestone 1 local data format; implementation and interoperability fixture available
- **Purpose:** Protect the Acord root signing seed at rest with an operator passphrase
- **Related:** [ADR-002](../decisions/ADR-002-server-identity-and-handshake.md), [server identity and handshake protocol](../protocols/server-identity-and-handshake-v1.md)

This document defines a portable encrypted file format independently of implementation language. It stores the 32-byte Ed25519 root seed, an independent 32-byte libp2p Ed25519 host-key seed, and the binding sequence floor. The recovery mnemonic restores the same root identity but MUST create a fresh libp2p host key; the key file is not a substitute for an offline mnemonic backup.

## 1. Passphrase input

The passphrase is a non-empty UTF-8 byte string. No Unicode normalization or trimming is performed. A terminal newline used to submit an interactive prompt is not part of the passphrase. Implementations MUST NOT put the passphrase in command-line arguments, environment variables, logs, or diagnostics. A passphrase MUST NOT be the source of the server identity key; it only encrypts the already-derived root seed.

Argon2id raises the cost of offline guesses, but it does not make a weak passphrase strong. Operators SHOULD use a unique, generated passphrase and keep the independent recovery mnemonic in offline backups.

## 2. Encryption profile

V1 uses the RFC 9106 Argon2id memory-constrained profile:

- Argon2 version: `0x13` (19).
- Memory: 65,536 KiB (64 MiB).
- Iterations: 3.
- Parallelism: 4 lanes.
- Salt: 16 fresh random bytes.
- Output: 32 bytes.

Use the derived 32-byte output directly as an AES-256 key. Encrypt the deterministic CBOR plaintext payload defined below using AES-256-GCM with a fresh 12-byte random nonce and a 16-byte authentication tag. Store ciphertext followed by the tag, as returned by the standard AES-GCM operation. A new salt and nonce MUST be generated whenever the file is newly encrypted or re-encrypted. [RFC 9106](https://www.rfc-editor.org/rfc/rfc9106.html) recommends this Argon2id profile when memory is constrained; [NIST SP 800-38D](https://csrc.nist.gov/pubs/sp/800/38/d/final) specifies GCM authenticated encryption.

The KDF parameters are fixed for v1. A reader MUST reject any other version, KDF, Argon2 version, parameter value, salt length, cipher, nonce length, or ciphertext length before performing the KDF. A future parameter profile requires a new file-format version.

## 3. File encoding

The file is one RFC 8949 core deterministic CBOR array with exactly nine elements:

```text
[1, "argon2id", 65536, 3, 4, salt, "aes-256-gcm", nonce, ciphertext_and_tag]
```

| Index | CBOR type | Required value |
|---:|---|---|
| 0 | unsigned integer | Format version `1` |
| 1 | text string | `argon2id` |
| 2 | unsigned integer | Memory in KiB: `65536` |
| 3 | unsigned integer | Iterations: `3` |
| 4 | unsigned integer | Parallelism: `4` |
| 5 | byte string | 16-byte random salt |
| 6 | text string | `aes-256-gcm` |
| 7 | byte string | 12-byte random nonce |
| 8 | byte string | Ciphertext plus 16-byte tag; total length 86–94 bytes |

Indefinite CBOR values, tags, trailing bytes, non-deterministic encodings, and any other array length are invalid. The maximum file size is 1,024 bytes.

## 4. Authenticated header

Before encryption or decryption, encode the first eight fields as their own deterministic CBOR array:

```text
header = CBOR([1, "argon2id", 65536, 3, 4, salt, "aes-256-gcm", nonce])
AAD = ASCII("Acord server keystore v1") || 0x00 || header
```

Pass `AAD` as the AES-GCM additional authenticated data. This binds the format version, KDF parameters, salt, cipher, and nonce to the ciphertext and prevents changing the stored header without authentication failure.

After decryption, the plaintext MUST decode as exactly this four-element deterministic CBOR array:

```text
[1, root_seed, libp2p_host_seed, binding_sequence_floor]
```

- Element 0 is unsigned integer `1`, the payload version.
- Element 1 is the 32-byte Ed25519 root seed from the identity protocol.
- Element 2 is a separate 32-byte Ed25519 seed used for the libp2p host key.
- Element 3 is an unsigned Unix-second timestamp. `0` means no sequence floor has been established. Otherwise it is the highest locally issued binding sequence, or the restore-time floor for a newly restored transport key.

The sequence floor is persisted so a running installation does not issue a binding that rolls back after a clock adjustment. Identity initialization generates the root seed from the recovery mnemonic, generates a fresh host-key seed independently, and sets this timestamp to `0`. Identity restore from a mnemonic MUST generate a new host-key seed and set the floor to the current Unix second; the first binding is issued at a later second.

On decryption, any AEAD authentication failure MUST produce a generic keystore unlock error. Do not distinguish a wrong passphrase from a modified file in externally observable diagnostics. After successful decryption, recompute the Ed25519 root public key and `server_id` according to the identity protocol, and recompute the libp2p Peer ID from the host seed; do not trust identity metadata from the file.

## 5. File handling and lifecycle

- Create the file with owner-only permissions (`0600` on POSIX systems) and equivalent owner-only access control on other systems.
- Do not follow a symlink when creating or replacing the key file.
- Write updates to a new temporary file in the same directory, flush and sync it, atomically rename it over the destination, then sync the directory where supported. Do not truncate the only valid keystore before the replacement is durable.
- Keep the decrypted seed in process memory only as long as needed for signing. Never log it or include it in crash diagnostics.
- Recovery imports the mnemonic, derives the same root key using the identity protocol, generates a new libp2p host key, and encrypts both into a new keystore with a fresh salt and nonce. The `server_id` stays the same while the Peer ID changes.
- If a passphrase is lost, the operator can restore from the recovery mnemonic and create a new keystore. If both are lost, the root identity cannot be recovered.

The operator-facing passphrase source is defined in [`server-process-v1.md`](server-process-v1.md): hidden interactive prompt or an owner-only passphrase file. Automated startup MUST use the file mechanism; command-line and environment-variable passphrases are forbidden.

## 6. Conformance

An implementation must verify Argon2id against the RFC 9106 test vectors and AES-GCM against NIST test vectors. Before claiming keystore-format interoperability, it must publish an Acord fixture containing the passphrase bytes, fixed test salt and nonce, root seed, derived key, AAD, ciphertext/tag, and decoded server ID. Production key generation MUST use fresh operating-system cryptographic randomness and MUST NOT use test fixtures.

The public Acord fixture is [`test-vectors/server-keystore-v1.json`](test-vectors/server-keystore-v1.json). It records the exact UTF-8 passphrase, salt, nonce, root and host seeds, binding sequence floor, Argon2id result, AAD, ciphertext/tag and derived server ID. It contains fixed insecure test values and MUST NOT be used as an operator keystore.
