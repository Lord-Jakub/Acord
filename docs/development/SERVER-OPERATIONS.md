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
