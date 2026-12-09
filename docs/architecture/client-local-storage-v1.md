# Client Local Storage v1

- **Status:** Implemented for the documented Linux desktop and browser profiles
- **Related:** [user identity v1](../protocols/user-identity-v1.md), [server keystore v1](server-keystore-v1.md), [system design](milestone-3-system-design.md), [ADR-006](../decisions/ADR-006-go-desktop-and-web-client.md)

The client owns the encrypted identity vault, local server bookmarks and a bounded encrypted read cache. Server profile/community/message state remains authoritative. Never persist bearer session tokens, challenge signatures, passphrases, plaintext recovery words or plaintext private key material.

## 1. Vault file format

Vault is a binary deterministic-CBOR envelope, maximum 1024 bytes. Integers and byte strings use shortest deterministic CBOR encoding. Outer value is the exact 10-element array:

```text
[1, "Acord user vault", 1, "argon2id", memory_kib, iterations,
  parallelism, salt16, nonce12, ciphertext]
```

`memory_kib=65536`, `iterations=3`, `parallelism=4`; salt is 16 fresh random bytes; nonce is 12 fresh random bytes. Argon2id v19 derives 32 bytes. AES-256-GCM encrypts the plaintext. AAD is deterministic CBOR encoding of the first nine fields, including salt and nonce. Ciphertext includes the 16-byte GCM tag.

Plaintext is deterministic CBOR `[1, entropy32]`, where entropy32 is the 32-byte BIP-39 entropy from user identity v1. Recovery words are generated/validated using that spec and its fixed empty BIP-39 passphrase; the local vault passphrase is only the Argon2id input and is never sent to the server. Passphrase must be non-empty valid UTF-8; do not trim or normalize. Unknown version, wrong lengths, excessive file size, invalid CBOR and authentication failure are errors with no partial output. Do not distinguish wrong passphrase from tampering in user-facing errors. Use the reviewed Argon2id/AES-GCM libraries already selected for the server keystore; domain label and AAD prevent cross-format substitution. Never reuse salt/nonce pairs.

Creation shows the recovery phrase once and requires confirmation of three randomly chosen positions before writing. File write is temp-file, fsync, atomic rename, owner-only permissions (0600 on Linux); reject symlink destinations. Desktop file path is under OS user application data. Import decrypts then verifies entropy/mnemonic; export copies the encrypted portable bytes. Changing passphrase decrypts and re-encrypts with fresh salt/nonce. Lock/logout drops identity secrets from application state as far as runtime permits.

## 2. Browser and desktop storage

Desktop stores identical vault bytes in an owner-only file under the operating-system user configuration directory and uses origin-local IndexedDB for the encrypted cache. The file is written through a synced temporary file and atomic replacement, rejects symlink destinations, and is keyed by server identity. Browser stores vault bytes and encrypted cache in origin-scoped IndexedDB; origin changes do not migrate data. Browser users export/import the vault to move between origins. Browser cache deletion or private browsing may lose cached history. App settings may include server URLs/IDs and theme; these are not identity credentials. Local storage adapters MUST NOT request remote UI code or upload vault/cache.

## 3. Cache encryption and limits

Cache key is HKDF-SHA-256 with IKM equal to the unlocked 32-byte identity entropy, salt equal to the 32 raw bytes obtained by base32-decoding the digest portion of `server_id` (see server identity v1), and info `ASCII("Acord client cache v1") || 0x00 || UTF8(user_id)`. Output is 32 bytes. Derive anew in memory on unlock; clear on lock. Each cache record is independently AES-256-GCM encrypted with fresh 12-byte nonce. AAD is deterministic CBOR `[1,server_id,user_id,record_type,record_id]`. Plaintext is the record's canonical UTF-8 JSON representation; cache ciphertext is never sent to server. Nonce uniqueness under a derived key is mandatory; generate random nonces and reject collision within the local account keyspace.

Cache is scoped by `(server_id,user_id)` and limited to 5,000 message records or 64 MiB total ciphertext, whichever is reached first; evict least-recently-viewed messages, preserving the newest messages per channel when possible. Keep no more than 100 cached channel metadata entries. When offline, label messages as cached/stale and disable all mutations. Reconnect fetches from each channel's last contiguous sequence and applies server revisions/tombstones. Cache can be cleared per server/account or globally. Lost/corrupt cache is disposable; it must not block login or server synchronization.

## 4. Client state and threat limits

Bearer sessions are process-memory only and expire as API v1 specifies. Private identity seed is memory-only while unlocked; server API receives only public key, signed proofs and public profile/message content. A compromised logged-in device can impersonate the identity and read its cache. A web app origin can change code and therefore can steal unlocked keys; desktop bundled assets reduce this origin risk. Vault encryption protects a powered-off copied file only to the strength of the user's passphrase and Argon2id parameters. The cache's identity-derived key does not protect data from a party able to unlock the vault.

## 5. Conformance

Publish deterministic test fixtures using test-only entropy, salt, nonce and passphrase. Test exact CBOR/AAD, derivation and AEAD bytes, wrong passphrase/tamper, malformed and oversized files, atomic write/permissions, mnemonic restore, passphrase change, cache AAD separation across server/user/record, nonce generation, cache eviction and lock cleanup. Test fixtures MUST be labeled public and never reused as real identities.
