Status: partial — the backup, restore and rollback steps for an install made by `inbai init` were run on a local trial install. `inbai backup --full` and `inbai restore --full`, also with `--with-mail` and back to `v0.1.0-beta.6`, were run on a test server with systemd, Docker, Stalwart and PostgreSQL. No step was run on a public server on the internet.

# Backup

This page shows how to back up an inbAI server, restore it, and roll back an upgrade. inbAI state and mail live in different places, and a backup of one does not include the other.

A full backup has four parts:

| Part | Where it lives | How to copy it |
| --- | --- | --- |
| inbAI database | the `inbai` database in the `postgres` container | `inbai backup --file` |
| Stalwart database: mail, attachments, accounts | the `stalwart` database in the same container | `pg_dump` |
| `config.json` | `<config-dir>` | `cp` |
| Stack folder, with `.env` | `<config-dir>/stack` | `cp -R` |

`inbai backup --full` copies all four, and the installed programs.

`<config-dir>` is the folder that holds `config.json`. [Install](install.md#config-directory) lists it for each operating system.

The `stalwart` Docker volume is not in the table. In this stack Stalwart keeps its data in the `stalwart` database, and the volume was empty in the test run. [Step 5](#5-check-that-the-stalwart-volume-is-empty) checks yours.

## Back up an install made by `inbai init`

This is for a server set up with `inbai init` in Docker mode, as in [Run inbAI on a public host](public-host.md) or the [Quickstart](quickstart.md). Run it on the server, as the user that ran `inbai init`:

```sh
inbai backup --full
```

[`inbai upgrade`](install.md#upgrade) makes this backup itself before it replaces anything.

The command stops `inbaid` and Stalwart, copies everything to a new folder, and starts them again. It starts `inbaid` after Stalwart answers. When Stalwart does not answer within 1 minute, the command starts `inbaid` anyway and exits 1: the error says whether the backup is complete, and `docker compose logs stalwart`, run in the stack folder, shows why. If Stalwart does not start, `inbaid` stays stopped too, and the error gives the commands that start both. The command writes the reason in `config.json.lock`, next to `config.json`, and `inbaid` waits while it is there. `inbai service install` removes it. It uses `sudo` only for `systemctl`. If you run `inbaid serve` in a terminal, stop it with Ctrl-C first and start it again after. While Stalwart is stopped, other mail servers cannot deliver to you. They keep the mail and try again later.

The folder is `~/inbai-backup-<time>-<version>`. `--dir` chooses another one, which must be new or empty. It holds:

| File | What it is |
| --- | --- |
| `inbai.json` | the inbAI database |
| `stalwart.sql` | the Stalwart database |
| `stalwart-volume.tar.gz` | the `stalwart` volume, only when it holds files. `inbai restore` does not put it back |
| `config.json`, `stack/` | the config file and the stack folder |
| `bin/inbai`, `bin/inbaid` | the installed programs |
| `version.txt`, `backup.json` | the version, and what `inbai restore --full` needs to know |

Copy the folder off the server. A copy can lose the file modes, so keep it where only you can read it.

> [!WARNING]
> Keep the whole folder as safe as the database password. It holds your mail, that password, and the operator token.

When a step fails, the command names the step, starts Stalwart and `inbaid` again, and leaves the folder. That folder is incomplete and has no `backup.json`. Delete it and run the backup again.

`--full` needs `inbaid` in the same folder as `inbai`. When this host has the `inbaid` service, `backup --full` and `restore --full` read which config file the unit gives `inbaid` (`--config` in `ExecStart=`, or `Environment=INBAI_CONFIG=`) so they hold the lock file next to that path. When the unit uses `EnvironmentFile=` or leaves `inbaid` to its default path, they stop before they stop `inbaid`: set `Environment=INBAI_CONFIG=<path>` in the unit, or follow [Back up by hand](#back-up-by-hand) and [Roll back by hand](#roll-back-by-hand). `v0.1.0-beta.3` and older do not have `--full`. For those, and for an install without the Docker stack, see [Back up by hand](#back-up-by-hand).

## Roll back an upgrade

To undo an upgrade, run the old `inbai` from the folder you made before the upgrade:

```sh
<folder>/bin/inbai restore --full <folder>
```

It shows what it replaces and asks first. `--yes` skips the question. Then it stops `inbaid`, puts the old programs back, runs `inbai init` with the stored settings, restores the inbAI database, and starts `inbaid`. It uses `sudo` only for `systemctl`, and to put the programs in a folder you cannot write to. The server stays public or local, as it is now.

> [!WARNING]
> A rollback loses what happened after the backup. Agents, keys, grants, and events made after it are gone. With `--with-mail`, inboxes and mail made after it are gone too.
>
> Keys, tokens, and secrets that you revoked or replaced after the backup work again. If you replaced a leaked secret after the backup, replace it again after the restore; see [Replace a leaked secret](leaked-secrets.md).

Without `--with-mail`, the Stalwart database stays as it is. Add `--with-mail` when you also [upgraded Stalwart](public-host.md#upgrade-stalwart) and the older version does not work with it, or when you want mail back as it was at the backup. It puts `config.json` and the Stalwart database back too.

The folder and the files in it must belong to you, and no other user may be able to write to them or to a folder above them. A folder like `/tmp`, where only the owner can rename a file, is fine. The command also refuses a backup made by another version than the program you run, or a `--with-mail` backup from another install, and it refuses when it cannot tell whether the host is public. With `--with-mail`, it refuses a backup of a public install when the host is local now. Each refusal says what to do, and nothing is changed.

When a step fails, the command says which step, what is stopped or replaced, and what to run next. It does not undo anything. The `inbaid` service stays stopped until a restore finishes or you run `inbai service install`.

To go back to `v0.1.0-beta.6` or older, first give the port back. Those versions open it themselves:

```sh
sudo systemctl disable --now inbaid.socket
<folder>/bin/inbai restore --full <folder>
```

Every hosted MCP client must sign in again; see [What a restore keeps](#what-a-restore-keeps).

The folder works only on the server it came from. For another server, see [Restore on a new or wiped server](#restore-on-a-new-or-wiped-server).

## Back up by hand

Use these steps when the installed version has no `inbai backup --full`. They are for the same kind of server. Run them on the server, as the user that ran `inbai init`. For an install with your own Stalwart or PostgreSQL, take the same four copies with the tools of that setup.

### 1. Set two shell variables

```sh
CONFIG_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/inbai"
BACKUP="$HOME/inbai-backup-$(date +%Y%m%d-%H%M)"
mkdir -m 700 "$BACKUP"
inbai version > "$BACKUP/version.txt"
```

On macOS, set `CONFIG_DIR="$HOME/Library/Application Support/inbai"` instead. `version.txt` records which release to install when you restore.

### 2. Stop inbaid and Stalwart

Stop `inbaid` so a sweep does not write during the copy. Stop Stalwart so no mail arrives between the copies. The first line keeps the `inbaid` service from working when a connection starts it: it waits while its lock file holds a text.

```sh
echo 'stopped by hand' > "$CONFIG_DIR/config.json.lock"
sudo systemctl stop inbaid
cd "$CONFIG_DIR/stack"
docker compose stop stalwart
```

If you run `inbaid serve` in a terminal instead of as a service, stop it with Ctrl-C. While Stalwart is stopped, other mail servers cannot deliver to you. They keep the mail and try again later.

### 3. Copy the inbAI database

`inbai backup` reads the database address from `databaseUrl` in `config.json`, so you need no variable.

Version `0.1.0-alpha.8` and older do not read it. Their `inbai backup` stops with `INBAI_DATABASE_URL is required. It is the inbAI database, not the Stalwart database.` On those versions, set the variable first. Use the `databaseUrl` value from `config.json`:

```sh
export INBAI_DATABASE_URL='<databaseUrl from config.json>'
```

The value holds the database password. Run `unset INBAI_DATABASE_URL` when the backup is done.

```sh
inbai backup --file "$BACKUP/inbai.json"
```

Expected, with your own numbers:

```text
backed up 2 events and 0 suppressed recipients
This file has no message bodies. Dump the Stalwart database and its volume as well.
```

### 4. Copy Stalwart's database

```sh
docker compose exec -T postgres pg_dump -U stalwart -d stalwart > "$BACKUP/stalwart.sql"
chmod 600 "$BACKUP/stalwart.sql"
```

This runs `pg_dump` inside the `postgres` container, so you need no port and no password on the host. Expected: no output, and a `stalwart.sql` file that is not empty. The file holds your mail, so `chmod` lets only your user read it.

### 5. Check that the Stalwart volume is empty

```sh
PROJECT="$(sed -n 's/^COMPOSE_PROJECT_NAME=//p' .env)"
docker run --rm -v "${PROJECT}_stalwart:/data:ro" alpine ls -A /data
```

Expected: no output. The volume is `/var/lib/stalwart` in the Stalwart container. Docker names it after the Compose project, which is `COMPOSE_PROJECT_NAME` in `.env`: `inbai_stalwart` unless you chose another name.

If the command lists files, your Stalwart keeps data outside its database. Archive the volume too:

```sh
docker run --rm -v "${PROJECT}_stalwart:/data:ro" -v "$BACKUP:/backup" alpine tar -czf /backup/stalwart-volume.tar.gz -C /data .
```

The restore steps on this page do not put that archive back.

You can skip the `caddy` volume. It holds the certificate for the API host, and Caddy gets a new one by itself.

### 6. Copy config.json and the stack folder

```sh
cp "$CONFIG_DIR/config.json" "$BACKUP/config.json"
cp -R "$CONFIG_DIR/stack" "$BACKUP/stack"
```

`config.json` holds the operator token, the service API key, and the database address with its password. The stack folder holds the Compose files and `.env`, which holds the database password. Without them you cannot open a restored database.

> [!WARNING]
> Keep the whole backup folder as safe as the database password. `inbai.json` has mode `0600` and holds webhook secrets, hashed client secrets, and the signing key.

### 7. Start Stalwart and inbaid again

```sh
docker compose start stalwart
sudo systemctl restart inbaid
: > "$CONFIG_DIR/config.json.lock"
```

Or start `inbaid serve` again in its terminal. Then copy the backup folder off the server. A copy can lose the file modes, so keep the copy where only you can read it.

## Restore on a new or wiped server

Restore puts the four parts back. Use a user with the same name and home folder as before, so `<config-dir>` is the same path. A restore to another path was not tested.

> [!WARNING]
> `inbai restore --file` replaces the inbAI tables without asking. It does not merge them with rows already there. Stop `inbaid` before you run it.

### 1. Install the same version

Install Docker and the release named in `version.txt`, as in [Install](install.md#install-script).

On a new server, point the DNS records at its address as in [Run inbAI on a public host](public-host.md#2-point-dns-at-the-server-and-set-reverse-dns).

### 2. Put config.json and the stack folder back

Copy the backup folder to the server, then:

```sh
CONFIG_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/inbai"
BACKUP="$HOME/inbai-backup-20261218-0300"
chmod 700 "$BACKUP"
chmod 600 "$BACKUP/inbai.json" "$BACKUP/stalwart.sql" "$BACKUP/config.json" "$BACKUP/stack/.env"
mkdir -p -m 700 "$CONFIG_DIR"
cp "$BACKUP/config.json" "$CONFIG_DIR/config.json"
cp -R "$BACKUP/stack" "$CONFIG_DIR/stack"
chmod 600 "$CONFIG_DIR/config.json" "$CONFIG_DIR/stack/.env"
```

Set `BACKUP` to the folder you copied. On macOS, set `CONFIG_DIR` as in the backup. The two `chmod` lines on the backup folder close it again, because a copy between servers can lose the file modes.

### 3. Start PostgreSQL and load Stalwart's database

```sh
cd "$CONFIG_DIR/stack"
docker compose up -d --wait postgres
docker compose exec -T postgres psql -U stalwart -d stalwart -v ON_ERROR_STOP=1 -q < "$BACKUP/stalwart.sql"
```

The first command starts PostgreSQL alone, with the password in `.env` and an empty `stalwart` database. The second loads the dump into it. Expected: one `set_config` row with an empty value, and no error.

### 4. Run init with the same domain

Run `inbai init` with the same domain and the same flags as the first time:

```sh
inbai init --domain agents.example.com
```

On a public install, add `--public`, and add `--no-service` so `inbaid` does not start before the restore.

`init` starts Stalwart on the restored database and keeps its domain, inboxes and mail. It prints a new connect code. Do not save it: the next step puts the connect code from the backup in force again.

### 5. Restore the inbAI database

If `version.txt` names `0.1.0-alpha.8` or older, set `INBAI_DATABASE_URL` first, as in [step 3 of the backup](#3-copy-the-inbai-database).

```sh
inbai restore --file "$BACKUP/inbai.json"
```

Expected, with the numbers of your backup:

```text
restored 2 events and 0 suppressed recipients
```

### 6. Start inbaid and check

Start `inbaid serve`. On a public install, run `inbai service install` instead. Then list an inbox:

```sh
inbai inbox list
inbai message list alice@agents.example.com
```

Expected: the inboxes and messages from before the backup. Inboxes and mail made after the backup are gone. Agents keep their client secrets and grants, and the connect code from before the backup works again.

On a public host, also run `inbai doctor`. Every hosted MCP client must sign in again; see [What a restore keeps](#what-a-restore-keeps).

## Roll back by hand

Use these steps for a backup you made by hand. Install the previous version and restore the backup you took with that version before the upgrade.

> [!WARNING]
> A rollback loses what happened after the backup. Restoring the inbAI database drops agents, keys, grants, and events made after it. Restoring Stalwart's database also drops inboxes and mail made after it.
>
> Keys, tokens, and secrets that you revoked or replaced after the backup work again. If you replaced a leaked secret after the backup, replace it again after the restore; see [Replace a leaked secret](leaked-secrets.md).

Run all rollback steps in one shell. Set the two variables first:

```sh
CONFIG_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/inbai"
BACKUP="$HOME/inbai-backup-20261218-0300"
```

Set `BACKUP` to the backup folder you took before the upgrade. On macOS, set `CONFIG_DIR` as in the backup. `version.txt` in that folder names the previous version.

### Restore only the inbAI database

Do this when the upgrade changed only the inbAI programs. Inboxes and mail made after the backup stay.

1. Stop `inbaid`. In a terminal, press Ctrl-C where `inbaid serve` runs. For the service, the text in the lock file keeps it from working until step 6:

   ```sh
   echo 'stopped by hand' > "$CONFIG_DIR/config.json.lock"
   sudo systemctl stop inbaid
   ```

   If the previous version is `v0.1.0-beta.6` or older, also run these two commands. Those versions open the port themselves, and a connection can have started `inbaid` again:

   ```sh
   sudo systemctl disable --now inbaid.socket
   sudo systemctl stop inbaid
   ```

2. Install the previous version, the one named in `"$BACKUP/version.txt"`, as in [Install](install.md#install-script).
3. Run `inbai init` with the same domain and the same flags as the first time. On a public install, add `--no-service`.
4. If the previous version is `0.1.0-alpha.8` or older, set the database address first. Those versions do not read `databaseUrl` from `config.json`, and their `inbai backup` and `inbai restore` stop without the variable. Use the `databaseUrl` value from `config.json`:

   ```sh
   export INBAI_DATABASE_URL='<databaseUrl from config.json>'
   ```

   The value holds the database password. Run `unset INBAI_DATABASE_URL` when the rollback is done.
5. Restore the inbAI database:

   ```sh
   inbai restore --file "$BACKUP/inbai.json"
   ```

6. Start `inbaid`. For the service, run these two commands in this order. A connection can have started the newer `inbaid`, which waits for the lock file, and the restart ends it before the lock file is empty:

   ```sh
   sudo systemctl restart inbaid
   : > "$CONFIG_DIR/config.json.lock"
   ```

   Otherwise empty the lock file and run `inbaid serve` in its terminal.

### Restore Stalwart's database too

Do this when you also [upgraded Stalwart](public-host.md#upgrade-stalwart) and the older version does not work with it, or when you want mail back as it was at the backup. After step 2 above, replace Stalwart's database and put the old `config.json` back:

```sh
cp "$BACKUP/config.json" "$CONFIG_DIR/config.json"
cd "$CONFIG_DIR/stack"
docker compose stop stalwart
docker compose exec -T postgres dropdb -U stalwart stalwart
docker compose exec -T postgres createdb -U stalwart stalwart
docker compose exec -T postgres psql -U stalwart -d stalwart -v ON_ERROR_STOP=1 -q < "$BACKUP/stalwart.sql"
```

Then go on with steps 3 to 6.

The test run rolled back from this version to `0.1.0-alpha.7` both ways. Both versions used the same Stalwart image, so a rollback across a Stalwart upgrade was not tested.

## What a backup holds

The inbAI database holds:

- inbox cursors
- the event feed
- webhook subscriptions and their secrets
- webhook deliveries
- the job queue
- the suppression list
- grants
- client credentials
- agent key hashes
- agent registrations
- agent suspensions
- the connect code hash and its settings
- the OAuth clients that registered for sign-in
- the connections sign-in made
- send quotas
- idempotency keys
- bulk jobs
- the audit log
- retention periods
- sender allowlists
- the mail domain list
- the signing key

`inbai backup --file` writes those tables to one file. The file does not contain message bodies. Rows the hourly prune deleted are not in the file. The file records when each event was logged and the last event id, so a restore keeps both. It has mode `0600`, also when it replaces a file that others could read. How an old file is replaced is in [Backup and restore](cli.md#backup-and-restore).

Stalwart holds messages and attachments in its own database. inbAI does not read Stalwart's tables.

If a backup leaked, replace its secrets as in [If everything leaked](leaked-secrets.md#if-everything-leaked).

`inbai backup --file` and `inbai restore --file` use `INBAI_DATABASE_URL` when it is set, and else `databaseUrl` in `config.json`. With `--full` they always use `databaseUrl`. `--config` chooses another file. They never print the address. After Docker-mode `inbai init`, that address points at `127.0.0.1:5433`, so run the commands on the host.

## What a restore keeps

The file has no authorization code, no refresh token, and no reconnect code, and a restore deletes those on the server. Every hosted MCP client that signed in must sign in again after a restore.

To keep a client's agent, run `inbai agent reconnect <agent>` for it and enter that code on the sign-in page. A sign-in with the connect code makes a new agent. `inbai connection list` shows which agent each restored connection named. The restored connections stay listed, and the agents they named keep their inboxes.

A file written by an earlier version restores too. A table that file does not include is left as it is, except agent keys, registrations, OAuth clients, and connections. They are replaced together with client credentials and suspensions, so a file that has those but no keys restores no key, no registration, no OAuth client, and no connection.

An earlier file's idempotency keys restore as completed, so a repeat of any request with such a key returns its first result. Its events count as logged at the restore, and new event ids start after the highest one in the file.

A message can arrive between the inbAI copy and the Stalwart copy. That is safe in one direction: after restore, the next sweep asks Stalwart for changes since the restored cursor, so mail that arrived after the cursor is still found. A message removed from Stalwart after the inbAI copy can leave an event whose message no longer exists. Read that event, and treat a missing message as already gone.

## Back up the deploy/compose stack

For the Compose stack in [deploy/compose](../../deploy/compose/README.md), `inbaid` also runs in a container. Stop `inbaid` first so a sweep does not write during the copy. Then take both copies before starting it again.

```sh
export INBAI_DATABASE_URL='postgres://stalwart:password@postgres:5432/inbai?sslmode=disable'
inbai backup --file inbai.json
```

On the Compose network that URL reaches the `inbai` database. The Compose file does not publish port 5432, so run the command where that host name resolves.

The Stalwart database is the `stalwart` database in the same Postgres service, and the message volume is the `stalwart` volume. Dump that database with `pg_dump` and archive the volume. Do this in the same window as `inbai backup`.

To restore, restore the Stalwart database and volume first, and start Stalwart. Then, with `inbaid` still stopped, replace the inbAI database:

```sh
export INBAI_DATABASE_URL='postgres://stalwart:password@postgres:5432/inbai?sslmode=disable'
inbai restore --file inbai.json
```

Start `inbaid` after it finishes.

## Test a restore

Restore into a second, empty `inbai` database. Point `INBAI_DATABASE_URL` at that database, run `inbai restore`, then `inbai backup` again and compare the two files. The event ids, cursors, and suppressed addresses should match.

Start `inbaid` against the second database only after that comparison, so it does not write into the copy you are checking.

## Next steps

- [Upgrade](install.md#upgrade)
- [Replace a leaked secret](leaked-secrets.md)
- [Run inbAI on a public host](public-host.md)
- [Troubleshooting](troubleshooting.md)
