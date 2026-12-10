# Server Backup and Restore

This procedure applies to the SQLite account, community, membership, profile/avatar, and message data configured by an Acord server. The database is not encrypted at rest; protect backup files as carefully as the database. The canonical command contract is in [server-process-v1.md](../architecture/server-process-v1.md), and SQLite file permissions are defined in [user-storage-sqlite-v1.md](../architecture/user-storage-sqlite-v1.md).

## Create a backup

Stop the server cleanly first. The backup command takes the database's exclusive Acord lock; it will fail if the server still owns the database.

```sh
bin/acord-server database backup \
  --config /path/to/server.json \
  --destination /path/to/private-backups/acord-2026-12-10.sqlite
```

The configured database must already exist. The destination must be a new path; the command never replaces an existing backup. It creates a missing destination directory with owner-only permissions, writes a consistent SQLite snapshot, sets the file to mode `0600`, syncs it, and publishes it atomically. Keep backups on storage with access controls equivalent to the server's private data directory. Copy or upload a backup only through a separately protected process.

The command exits with `0` on success, `2` for invalid command/config input, and `4` for storage, locking or filesystem failures. It does not print account data or secrets.

## Restore a backup

Restore only while the server is stopped. The procedure assumes a trusted backup created from this Acord database and a filesystem where same-directory rename is atomic.

1. Stop the server cleanly and verify the process has exited.
2. Create a new backup of the current configured database using the command above. Keep this pre-restore copy until the restored server is verified.
3. Resolve `storage.database_path` relative to the config file when it is not absolute. Copy the chosen backup to a temporary file in that database's directory. Set the temporary file to owner-only mode (`chmod 600`).
4. While the server remains stopped, atomically rename the temporary file over the configured database file. Remove stale `<database>-wal` and `<database>-shm` sidecars left by the replaced database before starting Acord.
5. Start the server normally. Startup applies any supported pending schema migrations and refuses unsupported/corrupt schemas. Verify `/readyz` reports `ready` and inspect the server log for migration or storage errors.
6. If startup or data checks fail, stop the server and restore the pre-restore database using the same procedure. Preserve the failed copy for diagnosis; do not overwrite either backup.

Do not copy the main SQLite file while the server is running. Do not mix a backup with WAL/SHM files from a different database state. A backup does not include server identity keys, client vaults, configuration, peer state or logs; restore those separately from their own protected backups if required. Restoring database data does not restore a lost server identity or change the server ID.

## Limits

- This CLI version offers backup, not an automated restore command.
- Backups contain public identity/profile information and community message data in plaintext SQLite form.
- Database backups do not include encrypted server keystores or client-held identity material.
- Linux is the exercised operational target. Filesystem ownership, permission and atomic-rename assumptions must be reviewed before using this procedure on another platform.

## Upgrade and rollback

1. Stop the server cleanly. Record the current binary version and preserve the config, peer-state file, encrypted server keystore and a fresh database backup in owner-only storage.
2. Install the new binary alongside the old one and replace it atomically on the same filesystem. Keep the previous binary until the upgraded process is verified.
3. Start with the existing config and peer-state file. Startup applies supported forward database and peer-state migrations; it fails closed on unknown or corrupt state. Do not delete peer state to work around an upgrade failure because it contains descriptor/identity high-water protection.
4. Verify readiness, local API behavior and the relevant federation journey. Inspect logs for migration, resource-limit and storage failures before discarding the old binary/backups.
5. To roll back after a schema/state migration, stop the server, restore the pre-upgrade database backup and peer-state copy together with the old binary/config, then verify readiness. Replacing only the binary is not a supported rollback across an incompatible schema migration.

There is no automatic config migration for production deployments in this procedure. Review each config-version change and migrate the config explicitly using the corresponding versioned config documentation. Keep the original config until the new server is verified.

## Monitor a server

Use the configured loopback health address (default `127.0.0.1:8081`):

```sh
curl --fail http://127.0.0.1:8081/healthz
curl --fail http://127.0.0.1:8081/readyz
df -h /path/to/server/data
du -sh /path/to/server/data/private
```

`/healthz` checks process liveness. `/readyz` checks required local startup dependencies and does not require an outbound federation peer. Monitor filesystem free space, database/WAL growth, backup age and server JSON logs through the host's service manager. Keep health and filesystem monitoring local; the health listener is not an authenticated remote administration API. Do not upload logs without checking them for endpoint details and other operator-sensitive data.
