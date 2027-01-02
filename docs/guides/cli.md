Status: current

# CLI

This page covers each `inbai` command group: what it does, its flags, and what it prints.

- `inbai help`, or `inbai` with no arguments, lists every command.
- `inbai help <command>`, or `--help` after any command, prints its usage, flags, and examples. The [CLI reference](../reference/cli.md) also collects them.
- `inbai version` prints `inbai` and the release version. A build from source prints `inbai 0.0.0-dev`.

Every command except `backup` and `restore` reads `<config-dir>/config.json` unless `--config` names another file. The path for each OS is in [install](install.md#config-directory).

Without `--config`, a command that reads a config file reads the one the environment variable `INBAI_CONFIG` names, when it is set and not empty. The command then says on stderr which file it uses. `restore --full` is the exception: without `--config` it uses the path the backup was made with.

Commands that call `inbaid` authenticate with the first of these that is set:

1. `INBAI_OPERATOR_TOKEN`
2. `INBAI_CLIENT_ID` with `INBAI_CLIENT_SECRET`
3. The client credentials `inbai login` stored
4. `operatorToken` from that file

After `inbai init`, that is the operator token, with nothing to export.

Flags go before the arguments, as in `inbai message get --json alice@example.com <message-id>`.

## init

`inbai init` sets up PostgreSQL, Stalwart, your domain, and `config.json` in one command when Docker Compose is available:

```sh
inbai init --domain example.com
```

### What Docker mode does

By default, Docker mode:

1. Writes a Compose stack into `<config-dir>/stack`.
2. Generates a PostgreSQL password, an operator password, and an operator token.
3. Pulls any missing images.
4. Starts Stalwart in recovery mode with an ephemeral password. The password is never written to disk.
5. Bootstraps the domain.
6. Writes `config.json` (mode `0600`).
7. Restarts Stalwart out of recovery mode.

> [!NOTE]
> Stopped with Ctrl-C or `SIGTERM`, init also restarts Stalwart out of recovery mode before it exits. Run it again to finish. See [Init was interrupted](troubleshooting.md#init-was-interrupted).

A config directory that init creates gets mode `0700`. An existing directory keeps its mode.

The stack keeps Stalwart's generated configuration in a temporary filesystem, so `docker compose down -v` removes every volume the stack creates.

### Ports

Loopback-only ports (`8443`, `2525`, `5433`, `8080`) are used by default. To change that:

- Pass `--public` on a server to bind port `25` on all interfaces and start a Caddy proxy on ports `80` and `443`. Stalwart's HTTPS port stays on loopback.
- Or override ports with `--pg-port`, `--https-port`, `--smtp-port`, and `--recovery-port`.

On a host with other users, a program of any of them can take a loopback port while the stack is stopped. So run inbAI on a host that you do not share, or that you share only with people you trust. [Config on a shared server](install.md#config-on-a-shared-server) says where to keep the config on such a host. It does not protect the ports.

Before init starts Stalwart, it checks that no other program holds the recovery port (`8080`). On a rerun it stops the stack's Stalwart for this check. Before it signs in there, it asks Docker whether the stack's Stalwart runs with that port. If a check fails, init stops. On a Mac with OrbStack, Docker can say yes while another program has the port, so do not start a program on that port while init runs. When Docker runs on another machine, init skips the first check. See [Init says the recovery port is not free](troubleshooting.md#init-says-the-recovery-port-is-not-free).

The stack publishes no SMTP submission port, because agents send through the API. `--submission-port` is deprecated and ignored. Init prints a notice when it is given.

`--stack-dir` chooses another directory for the Compose files. On a rerun whose config already has a domain, init accepts another `--stack-dir` when that folder has no `.env` yet, or when it is the same stack moved to a new path (its `.env` has the PostgreSQL password from `config.json`). When that folder already holds the `.env` of another stack, init stops (exit 2, nothing changed), also with `--new-install`.

### Checks before a public install

With `--public`, init first runs three checks:

| Check | When it fails |
| --- | --- |
| Ports 25 (or `--smtp-port`), 80, and 443 are free | A taken port stops init before it writes any file. |
| Outbound port 25 is open | Init only warns. |
| The mail host's reverse DNS matches | Init only warns. |

`--skip-preflight` skips all three. With `--json`, the output has a `preflight` array of `name`, `status` (`ok`, `warning`, or `skipped`), and `detail`. See [Set up the server](public-host.md#4-set-up-the-server).

### External mode

To bootstrap an already-running Stalwart instance instead of starting Docker Compose, pass `--url` (or `--no-docker`) with `INBAI_RECOVERY_PASSWORD`:

```sh
export INBAI_RECOVERY_PASSWORD='the-recovery-password'
inbai init --url http://127.0.0.1:8080 --domain example.com
```

In external mode, init says so on the first line of standard error (not with `--json`). The line names what chose it:

- `init: external mode, because INBAI_RECOVERY_PASSWORD is set in the environment`
- or `--url is set`
- or `--no-docker is set`

Docker mode is the default and prints no such line. A variable left in your shell therefore still selects external mode, but not silently.

In external mode, `--public`, `--stack-dir`, `--pg-port`, `--https-port`, `--smtp-port`, and `--recovery-port` are an error (exit 2, nothing written). Only Docker mode uses them.

A rerun in external mode needs `--url` or `--no-docker`, and `INBAI_RECOVERY_PASSWORD`, like the first run. Without them, init stops (exit 2, nothing written), so it does not start a Docker stack for an external install.

### Flags

| Flag | What it does |
| --- | --- |
| `--domain` | The DNS domain to create. A first run needs it. A rerun uses the stored domain when you leave it out, and refuses a different one. |
| `--hostname` | The mail host name. It defaults to `mail.<domain>` on a first run. A rerun keeps the stored mail host name unless you pass the flag. |
| `--stalwart-url` | The HTTPS URL stored for later commands: `https://127.0.0.1:8443` in Docker mode, with or without `--public`, and `https://127.0.0.1` in external mode. |
| `--api-url` | The address of `inbaid` that every later command uses (`http://127.0.0.1:8787` when you do not set it). It must be an http or https URL with a host. A rerun keeps the stored address unless you pass the flag. |
| `--config` | Sets the file path. |
| `--new-install` | Sets up a new install when this host already has one and init does not find its config. See [When init does not find the config](#when-init-does-not-find-the-config). |
| `--json` | Prints the domain, the operator login, the retention period, the API URL, and the config path. |

A `--hostname` value you pass is trimmed, lowercased, and stripped of one trailing dot. It must be a DNS host name with at least two labels (`mx.example.com`), or init exits with an error before it writes anything.

Use `--api-url` when `inbaid` listens on another address or port. Also use it to keep a second config apart from a server that already answers on 8787.

`--json` never prints the service API key, the operator token, the operator password, or the database URL.

The command prints the retention period. A new install gets 30 days.

### Pull and start-up timeouts

Docker's pull progress goes to standard error. The pull has 30 minutes. After it, Stalwart has 5 minutes to answer.

On a timeout, init prints:

- the Stalwart container's state
- the last 40 lines of the Stalwart log
- the last 15 lines of the PostgreSQL log

When the PostgreSQL log shows a password failure, it also prints the command that removes volumes left by an earlier install with the same Compose project.

### The first connect code

After writing `config.json`, init makes the server's first [connect code](agents.md#connect-code) when it can reach the inbAI database, as it can in Docker mode.

- It prints the code once, with the URL agents register at. It writes it to no file and no log.
- With `--public`, it makes the code after the service step. It holds Ctrl-C and SIGTERM until it has printed the code, so a code is never made without being shown.
- `--json` returns it as `connectCode`.
- A rerun keeps the code and says one is set (`connectCodeSet` in JSON).
- When init has no database URL or cannot reach the database, it prints why. It also prints the command to run once `inbaid` is up, `inbai connect-code rotate` (`connectCodeNext` in JSON).

### Service install on a public host

With `--public` in Docker mode, init runs [`inbai service install`](#service) when the host is Linux with systemd. Then `inbaid` runs as a service and starts at boot.

It does this before it prints its result, because `sudo` may prompt for a password and the health check may take 30 seconds. `--no-service` skips it. A first init stops before it changes anything when the service uses another config file: see [When init does not find the config](#when-init-does-not-find-the-config).

If the service cannot be installed, init still succeeds. That covers no systemd, not Linux, `sudo` missing or refused, and `inbaid` not found. The `Server` group says why, and `Do next` has a step to run `inbai service install`, or `inbaid serve`.

With `--json`, init does not prompt. It installs the service only when it is root or `sudo -n true` succeeds. It adds a `service` object (`installed`, `detail`) to the output.

Local init and external mode do not install the service. When the service of this host uses this config and has no active `inbaid.socket`, as an older version leaves it, they run `inbai service install` once to add the socket. A service that uses another config stays as it is. `--no-service` skips that too.

### The summary

In Docker mode, init ends with one summary on standard output, in groups:

| Group | What it has |
| --- | --- |
| `Save now` | The connect code, when init made one. |
| `Connect agents` | The URLs agents use. It says when a code is already set. |
| `Do next` | The steps left, numbered. A first local init lists how to start `inbaid serve` and send a first message. When the systemd service uses this config, it leaves out that command. A first public init lists the DNS records, the ports, and `inbai doctor --wait 30m`. A rerun lists less, as in [Run init again](#run-init-again). |
| `Required DNS records` | Public only. Each record that mail needs, with its status. It names the optional ones. Which records are required is in [Domain setup](domain-setup.md#the-records). |
| `Server` | The service, the config path, the stack and how to stop it, the API URL, the operator login, and the retention period. |

External mode prints one line per fact instead. It ends with `Set STALWART_RECOVERY_MODE=0 and start the stack again before sending mail.`

### Public and local hosts

On a host that is a public install, init without `--public` keeps the host public, as if you gave `--public`. It prints one line on standard error: `init: this host is a public install and stays public; give --local to switch it back to a local trial`. A local host stays local until you give `--public`.

A host counts as public when one of these is true:

- `config.json` has the `publicUrl` that `--public` wrote.
- The stack's `.env` has the `public` profile.
- The stack's `.env` publishes SMTP or HTTPS on every interface, as an install older than Caddy does.

When only the first is true, the config says public and the stack does not publish its ports. Init without `--public` and `--local` then stops (exit 2, nothing written) and asks for one of the two flags.

`--local` states that you mean to switch back. Init then:

- writes a local stack
- removes the Caddy container
- clears `publicUrl` if `--public` wrote it, that is if it is `https://` and the host in the stack's `Caddyfile`

A `publicUrl` set by hand stays. The `inbaid` service stays installed; `inbai service uninstall` removes it. Init lists what changed, or adds a `switchedToLocal` object to the `--json` output.

`--local` on a host that is not public changes nothing. `--local` with `--public`, and `--local` in external mode, are usage errors. See [Switch back to a local trial](public-host.md#switch-back-to-a-local-trial).

### Run init again

A rerun needs no flags in Docker mode: `inbai init`. A flag you leave out keeps its stored value.

On a rerun of the same install, `Do next` leaves out the steps of a first install:

- On a public host with the same domain, mail host name and API host name, it says to run `inbai doctor`. Before that it has a step to start or repair `inbaid`, or to make a connect code, when one is needed. `Required DNS records` is still printed.
- On a local install, it says to stop `inbaid` if it runs and to start it again. It has a step to make a connect code when one is needed.
- On a local install where the systemd service uses this config, it says to restart the service: `sudo systemctl restart inbaid`. It leaves that out when this run restarted the service, and in `inbai upgrade`, which restarts it after `init`. When no step is left, `Do next` is not printed.

On a public host, a changed mail host or API host name gives the full list. So does the first `--public` on a local install.

Running init again reuses what is already saved on disk: the domain, the roles, the accounts, the PostgreSQL password, the operator password, the operator token, and the retention period.

It also brings the Stalwart side up to date:

- A role missing a permission inbAI needs gets it. Permissions added by hand are kept.
- Stalwart is set to write its own `Authentication-Results` header on every message it accepts.
- Stalwart gets a certificate that `inbaid` and `inbai` know it by, if it has none. Init saves the SHA-256 of its public key as `stalwartCertSha256` in `config.json`. When an existing `config.json` has no value there, init replaces the certificate an earlier run made. See [Other secrets](leaked-secrets.md#other-secrets). Stalwart holds the private key, and init does not write it to a file. When the saved value changes, init says so in one line on stderr. That is normal after the data of Stalwart was removed, for example with `docker compose down -v`.

A config without an operator password gets a new one, and Docker mode sets it on `operator@<domain>`.

In Docker mode, a rerun also checks the saved API key against Stalwart:

| Stalwart's answer | What init does |
| --- | --- |
| 401 or 403, as after `docker compose down -v` | Issues a new key, saves it, and removes the service account's earlier keys from Stalwart. |
| The check fails any other way | Keeps the key and says so. |

### When init does not find the config

When the stack folder belongs to a finished install and the config file is not there, or has no domain in it, init stops (exit 2, nothing written). It names the stack folder and the config it looked for, and the config that the systemd service uses when that is another file. Then do one of these:

- **Run init for the install that is there:** give its config file with `--config` or `INBAI_CONFIG`.
- **Set up a new install:** give `--new-install`. When the volumes of the earlier install still exist, init keeps its domain, inboxes and mail in Stalwart, but replaces the API key and the operator password. The earlier config stops working, and so does an `inbaid` that uses it. When Docker's containers for the project belong to a stack in another folder, init stops and names that folder instead, because its database has another password. The new config does not list the kept inboxes, but the message commands find them on the server: see [Which address you can use](#which-address-you-can-use). `inbaid` can also delete mail that is older than 30 days: see [Keep older mail in a new install](#keep-older-mail-in-a-new-install).

In Docker mode, init also asks Docker for the volumes `<project>_stalwart` and `<project>_postgres`. The project is `COMPOSE_PROJECT_NAME` from the environment, else from `.env` in the stack folder, else `inbai`. When a volume exists but the stack folder has no stack of that project, another install has the data. Init then stops, also with `--new-install`, because a new stack does not have the password of that database. Do one of these:

- **Run init for the install that has the data:** give its config file with `--config` or `INBAI_CONFIG`, or its stack folder with `--stack-dir`.
- **Set up a second install:** set `COMPOSE_PROJECT_NAME` to another name, and choose ports that are free.

A public init installs the systemd service, and a host has only one. When that service uses another config file, or init cannot find out which one it uses, `init --public` stops before it takes the service from the other install. A config file that does not exist any more does not count. `inbai` reads `--config` in `ExecStart=` and `Environment=INBAI_CONFIG=` from the unit; a unit written by hand counts when it leaves `inbaid` to its default path or uses `EnvironmentFile=`. Give that config file with `--config` or `INBAI_CONFIG`, or give `--new-install` to replace the service. With `--no-service`, and in a local init, init leaves the service alone. It then goes on, except after `docker compose down -v`; see below.

Init also stops when it cannot tell: when Docker does not answer, when it cannot read `.env`, or when `COMPOSE_PROJECT_NAME` is not a name that Compose allows. The message says what is wrong. If the name has quotes around it in `.env`, remove them.

These runs need no flag:

- A first run that failed or was stopped halfway. Init leaves a file `first-init` in the stack folder until it is done, so it knows the next run belongs to the same setup. A first run that stopped halfway with an older version has no such file. If the config was never written, run init once with `--new-install`. When the containers of the project belong to a stack in another folder by now, init stops and names that folder, also with `--new-install`. If you moved that folder to this place, remove the old containers with `docker compose -p <project> down`, which keeps the data, and run init again. If you deleted that folder, do not do that: its database has another password, and the old containers can hold the last copy of it.
- A run after `docker compose down -v` with the config deleted. When Docker has neither volume any more, init says so and goes on. It stops when the systemd service of this host uses another config file, or when init cannot find out which one it uses. When this run fails after Docker has the volumes again, the next one needs `--new-install`.

In external mode there is no stack folder to look at. There init stops only when the systemd service of this host uses another config file, or when init cannot find out which one it uses. Here too, a config file that does not exist any more does not count.

`--new-install` has no effect when init finds the config.

#### Keep older mail in a new install

A new config keeps mail for 30 days. `inbaid` deletes older mail as soon as it starts with that config, and `init --public` starts it. A period that you set earlier with `inbai retention --days` is in the inbAI database, so it still applies when that database is the same. If you never set one, or are not sure, do this:

1. If this host has the `inbaid` service, stop it: `sudo systemctl stop inbaid.socket inbaid`. A service whose config is missing tries again every few seconds, and would start as soon as init writes the file.
2. Run init with `--new-install --no-service` and the flags you need.
3. Change `retentionDays` in the new config file. `0` keeps all mail. `inbai retention --days` cannot do this yet, because it needs a running `inbaid`.
4. Start `inbaid`. For the service, run `inbai service install`, with `--config` if the file is not in the default place.

## upgrade

`inbai upgrade` moves a Docker-mode install on Linux or macOS to the newest release. Run it as the user that ran `inbai init`. When and how to use it is in [Upgrade](install.md#upgrade).

It:

1. Shows the plan and asks. `--yes` skips the question. `--dry-run` stops after the plan and changes nothing.
2. Downloads the release from GitHub and checks it against `checksums.txt`. When the download or the check fails, nothing is changed. The checksum file comes from the same release as the archive, so this detects a damaged or incomplete download. It does not detect a compromised release.
3. Makes the backup of `inbai backup --full`. `--no-backup` skips it.
4. Replaces `inbai` and `inbaid` in their folder, with `sudo` when you cannot write to it.
5. Runs the new `inbai init` with the config file and no other flag.
6. When systemd runs `inbaid`, restarts it if `init` did not, checks that systemd holds its port, waits until it answers, and runs `inbai doctor`.

`--version` chooses a release. An older one than the installed version is refused. `--config` chooses the config file.

It exits 0 when every step passed. What `doctor` finds does not change that. When a step fails, it exits 1 and prints what is replaced, where the backup is, and the command that rolls back. It does not roll back by itself.

## service

`inbai service install` makes `inbaid` run as a systemd service that starts at boot. Run it as the user that ran `inbai init`, after `init` has written `config.json`. `inbai init --public` already runs it.

```sh
inbai service install
```

On Linux with systemd, it:

1. Finds the user, the config file, and `inbaid`:
   - the user is the current user
   - the absolute path of `config.json` comes from `--config`, else `INBAI_CONFIG`, else the default path
   - the absolute path of `inbaid` comes from `--inbaid`, else the `inbaid` next to `inbai`, else the one on `PATH`

   It stops with a message if the config file does not exist or `inbaid` is not found. It refuses a user name or path that has whitespace, `%`, `$`, a quote, or a backslash, because it does not escape them for systemd.
2. Writes the packaged unit, unchanged, to `/etc/systemd/system/inbaid.service`. It also writes a drop-in, `/etc/systemd/system/inbaid.service.d/10-inbai.conf`, that always sets `User=`, `Environment=INBAI_CONFIG=`, and `BindReadOnlyPaths=`.

   The unit hides the home folders from `inbaid`. `BindReadOnlyPaths=` shows it the config file, and, when they are in a home folder, `inbaid` itself and the files that the database address in the config uses. The drop-in adds `RestrictAddressFamilies=AF_UNIX` when that address is a Unix socket.

   It adds `ExecStart=` in two cases, both described in [install](install.md#run-inbaid-as-a-service): `inbaid` is not at `/usr/local/bin/inbaid`, or `apiUrl` is an `http` loopback address with a port, other than `http://127.0.0.1:8787`. In the second case `ExecStart=` carries `--addr` with that address.

   In the same way it writes `inbaid.socket` and a drop-in, `inbaid.socket.d/10-inbai.conf`, with `ListenStream=` set to the same address. With that socket systemd holds the port, also while `inbaid` restarts.
3. Runs `systemctl daemon-reload`, enables both units, stops `inbaid`, starts the socket, and starts `inbaid`. When systemd holds the address already, it only restarts `inbaid`.

   | What goes wrong | What it does |
   | --- | --- |
   | Another program listens on the address, and `inbaid` does not run | Says so. Nothing is changed. |
   | A file cannot be written, on an install from before | Puts the old files back. An `inbaid` that ran still runs. |
   | A later step fails, on an install from before | Puts the old units back as they were: running or stopped, and enabled or disabled. |
   | A later step fails when systemd holds the address already | Leaves the new units. systemd still holds the address. |
   | A step fails on a first install | Leaves the new files. Run it again to finish. |
   | You press Ctrl-C, or the SSH session closes, in one of these steps | Does the same as when that step fails. |

   When the address is another one than before, restart every running `inbai mcp serve`. It keeps the address it started with, and sends nothing there when systemd does not hold it any more.

   When `sudo` asks for a password, it cannot ask after the SSH session closed. `inbaid` can then stay stopped with the new units. Run `inbai service install` again.
4. Waits up to 30 seconds for `GET <apiUrl>/healthz` to answer 200. On a timeout it prints `journalctl -u inbaid -e` and exits 1.

When the user is not root, each privileged step runs through `sudo`, which may prompt. If `sudo` is not installed, the command prints the commands to run as root.

| Flag | What it does |
| --- | --- |
| `--dry-run` | Prints the four files and every command, and changes nothing. |
| `--json` | Prints the result. |

On macOS, Windows, or a Linux host without systemd, it changes nothing and exits 1.

### Status and uninstall

- `inbai service status` prints whether the service is active and enabled, whether `inbaid.socket` is active and holds the address of the API URL, and whether `/healthz` answers. When only the socket is active, it does not ask `/healthz`, because that would start `inbaid`. It exits 1 unless both are active and `inbaid` answers.
- On a host that has the service, a command sends a token or a client secret to an `http` address of that host only when systemd holds that address for `inbaid`. Otherwise it sends nothing and stops. With the config file of the service, it says to run `inbai service install`. A second `inbaid` on another port of that host, or a tunnel to a local port, is refused too, and there is no setting that allows it. Use the `https` address of the other `inbaid`, or run it and `inbai` on a host without the service.
- `inbai service uninstall` stops and disables the service and its socket and removes the units and the drop-ins. It leaves `config.json` and the containers alone.

## login

`inbai login` verifies credentials against `inbaid` and saves them in the config file (mode `0600`). Later commands then do not require exporting tokens on every run.

With an operator token:

```sh
# The token inbaid runs with: operatorToken in the server's config.json,
# or the INBAI_OPERATOR_TOKEN it was started with.
export INBAI_OPERATOR_TOKEN='the-operator-token'
inbai login --url http://127.0.0.1:8787
```

With an OAuth client credential:

```sh
export INBAI_CLIENT_SECRET='the-client-secret'
inbai login --url http://127.0.0.1:8787 --client-id <client-id>
```

### Run the CLI on another machine

On the host where `inbai init` ran, the CLI already has the token and no login is needed. Use `login` to run the CLI on another machine:

1. Put a TLS reverse proxy in front of `inbaid`.
2. Run `inbai login --url https://inbai.example.com` on the other machine.

With an `http` URL on another machine, `login` and later commands print a warning to standard error, because the token travels unencrypted. They still run. `localhost` and loopback addresses get no warning.

That writes a config file with only `apiUrl` and the credential. So `init`, `domain add`, `domain relay`, and `doctor` stay on the server host.

Message commands and `inbox delete` also work for inboxes that another machine created. Give the full address, because this config has no domain that a short name such as `alice` could stand for. See [Which address you can use](#which-address-you-can-use).

### Flags

| Flag | What it does |
| --- | --- |
| `--url` | Updates `apiUrl` in the config file. It defaults to the saved `apiUrl` or `http://127.0.0.1:8787`. |
| `--client-id` | The client id to log in with. `INBAI_CLIENT_ID` may be used instead. |
| `--json` | Prints the API URL, auth mode, client id (when set), and config path. It does not print secrets or bearer tokens. |
| `--clear` | Removes the stored `clientId` and `clientSecret` only, and leaves `operatorToken`. |

### What login stores

- Logging in with a client id stores `clientId` and `clientSecret`. It leaves `operatorToken` in the config file, because `inbaid serve` reads its operator token from that file.
- The CLI then acts as that client, since stored client credentials come before the stored `operatorToken`.
- Logging in with `INBAI_OPERATOR_TOKEN` stores that token and removes the stored client credentials.

Environment variables (`INBAI_OPERATOR_TOKEN`, `INBAI_CLIENT_ID`/`INBAI_CLIENT_SECRET`) still take precedence over stored credentials when set.

## domain add

`inbai domain add` prints the DNS records for the domain in the config file and checks the MX and TXT records. It prints a `Required` and an `Optional` table with the columns `TYPE`, `HOST`, `PRIORITY`, `STATUS`, and `VALUE`, and counts the records an inbAI host does not need.

`HOST` is the name without the DNS zone, and `@` is the zone itself. The command finds the zone with an NS lookup and names it above the tables. The details are in [domain setup](domain-setup.md#print-and-check-the-records).

| Flag | What it does |
| --- | --- |
| `--dns-zone` | Sets the DNS zone that `HOST` is relative to, instead of the NS lookup. It must be the domain or a parent of it. |
| `--format` | `table` (the default) or `zone`. `zone` prints the zone file and one status line per MX and TXT record, as earlier versions did. |
| `--json` | Prints the zone, the DNS zone, and each check with its host, value, and whether it is required. It does not depend on `--format`. |
| `--tls-insecure` | Skips certificate verification for a Stalwart URL that is not on localhost. `domain relay` and `doctor` take the same flag. What happens on localhost is in [domain setup](domain-setup.md#print-and-check-the-records). |

### Add another mail domain

`inbai domain add --domain example.org` adds another mail domain to the server:

```sh
inbai domain add --domain example.org
```

It does three things:

1. Creates the domain in Stalwart.
2. Prints its DNS records.
3. Asks the running `inbaid` to put the domain on its list. `inbaid` needs PostgreSQL for that list.

The new domain is operator-only: you can create inboxes in it, and agents cannot. `--open` opens it to agents in the same run, as `inbai domain open` does.

When `inbaid` does not answer, the command still prints the records, says that `inbaid` does not list the domain yet, and exits 1. Start `inbaid` and run the command again. A rerun is safe, and it does not close a domain that is open.

## domain list, open, and close

These three commands call `inbaid` with the operator token. They need `inbaid` to have a database.

| Command | What it does |
| --- | --- |
| `inbai domain list` | Prints each mail domain and whether it is open to agents or operator-only. The config domain is first. `--json` prints the API response. |
| `inbai domain open example.org` | Lets every agent that may create inboxes create them in that domain. |
| `inbai domain close example.org` | Makes the domain operator-only again. |

Open and close both apply to the next request, with no restart of `inbaid`.

- Publish the domain's DNS records before you open it. Mail to an address in a domain without them does not arrive.
- Closing a domain stops agents from creating inboxes in it. The inboxes it holds keep sending and receiving, and their grants do not change.
- Opening a domain opens it to every agent with `inbox:create` or `inbox:provision`. To give one agent an address in an operator-only domain, create the inbox yourself and run `inbai agent grant <agent> <inbox-id> <permission>`.
- The config domain is open unless you run `inbai domain close` for it.
- A domain cannot be removed. Close it instead.

The whole flow is in [more mail domains](public-host.md#more-mail-domains).

## domain relay

`inbai domain relay` sends mail for other domains through an authenticated SMTP relay. Mail for a domain this server hosts stays local.

```sh
export INBAI_RELAY_PASSWORD='the-relay-password'
inbai domain relay --host smtp.example.net --user mailer
```

### Passwords

- The relay password is `INBAI_RELAY_PASSWORD`.
- The command signs in as `operator@<domain>`. It does not use the service API key.
- The operator password is `INBAI_OPERATOR_PASSWORD` when it is set. Otherwise the command uses the operator password that Docker-mode `inbai init` stored in `config.json`.
- After external-mode init, the operator password is the value init used as `INBAI_RECOVERY_PASSWORD`, so export one of the two.

### Flags

| Flag | What it does |
| --- | --- |
| `--port` | Defaults to 587. |
| `--implicit-tls` | For a relay that uses TLS from the first byte, as on port 465. Without it, the relay must offer STARTTLS. |
| `--allow-invalid-certs` | Accepts a certificate that does not validate. The connection is still encrypted. Without it, every try checks the certificate. |
| `--allow-unencrypted` | For a relay without encryption on a private network. Sends mail and password unencrypted when the relay offers no STARTTLS. When it offers STARTTLS, the certificate is still checked. Not with `--implicit-tls` or `--off`. |
| `--json` | Prints the host, port, and user, and whether encryption and a valid certificate are required. `notices` lists what you must know about the change, such as a rule in Stalwart that was replaced. It does not print the password. |
| `--off` | Sends other domains to their MX hosts again. |

### Encryption

The connection to the relay must be encrypted, and the certificate of the relay must be valid for the name in `--host`. What happens to mail when it is not is in [Outbound mail](domain-setup.md#outbound-mail).

Each run sets the connection anew. So run the command without `--allow-unencrypted` or `--allow-invalid-certs` to require encryption or a valid certificate again.

The command stores a TLS strategy named `inbai-relay` in Stalwart and sets the `tls` rule for outbound mail to use it for the relay. It checks both before it loads the change. When the rule was one you wrote, the command replaces it and prints the old one. `--off` puts Stalwart's own rule back and removes the strategy. A rule you wrote after you set the relay stays as it is.

### If Stalwart refuses the change

The operator role holds the permissions to change the route and its TLS strategy, and to reload Stalwart's settings. The service account does not receive them.

When the change is stored but the reload fails, the command says so and exits 1. Stalwart may then deliver as before until it restarts.

When Stalwart does not take the TLS strategy, the command stores no relay and no password, and exits 1. Otherwise Stalwart stores the relay and the rules that use it one by one. When it refuses one of them, the command says that a part may be stored, and exits 1. Fix the cause and run the command again.

If Stalwart refuses the change, run `inbai upgrade`, or `inbai init` again: a rerun of `init` adds any permission a role is missing. Docker mode starts recovery mode itself. An external Stalwart must be in recovery mode first.

## doctor

`inbai doctor` checks the MX and TXT records of the zone with the same split as `init`. A required record that is missing fails. An optional record is shown, as `optional, not published` when it is missing, and never fails. A record that inbAI does not need gets no line. Then it checks:

- that the `A` records of the mail host and the API host point to this server's public IPv4 address
- reverse DNS
- port 25
- TLS on port 443
- the Spamhaus ZEN and SpamCop blocklists
- whether `inbaid` can check that it talks to the mail server it set up. When it cannot, a `Mail server: warning` line says so and never changes the exit code
- whether agents can register with the connect code, in a `Registration` line that never changes the exit code

| Flag | What it does |
| --- | --- |
| `--address 203.0.113.7` | This server's public IPv4 address, for the `Address` and `API address` lines. Without it, `doctor` takes the public IPv4 addresses of this machine's interfaces. Those lines say `not checked`, and count as passed, when there is none, or when the Stalwart URL is not on loopback, so `doctor` runs on another machine. A value that is not an IPv4 address exits 2. |
| `--json` | Prints each check and whether the report is healthy. A check on an optional record has `"optional": true`. |
| `--wait 30m` | Keeps checking every 20 seconds until every check passes or the time runs out. After the first list, it prints only the lines that changed. It exits 1 when the time runs out, and `--json` then prints once at the end. The last round may end up to 30 seconds after the time. |

| Exit code | When |
| --- | --- |
| `0` | The report is healthy. |
| `1` | Any check needs a fix. |

How to read a line is in [troubleshooting](troubleshooting.md).

## inbox create

`inbai inbox create <local-part>` asks `inbaid` to create one address. It finds a token in the order listed at the top of this page: the environment first, then the config file. It uses `apiUrl` from the config file, or `http://127.0.0.1:8787`.

```sh
inbai inbox create alice
```

That creates `alice@example.com` when the config domain is `example.com`. The argument is the name before the `@` only. The address and account id are written into the config file.

A name that is empty, holds `@`, `/`, or a space, or starts or ends with a dot, or holds two dots in a row, or is longer than 64 bytes, stops with `400` and the reason. So does a name with any other character that is not a letter, a digit, a dot, or one of the symbols ``!#$%&'*-=?^_{|}~` ``. An invisible character such as a zero-width space is one of those.

A name may not hold `+`, because mail to `alice+anything@example.com` is delivered to `alice`.

| Flag | What it does |
| --- | --- |
| `--quota-bytes` | Sets the inbox's storage cap. |
| `--domain` | `inbai inbox create --domain example.org hello` creates `hello@example.org`, in a domain that `inbai domain add --domain` added. |
| `--json` | Prints the API response instead of a sentence. |

When an account already has that address, the command fails with a conflict and changes nothing. `operator` and `service` are refused the same way: `inbai init` created those accounts for itself, and they are not inboxes.

### inbox list and delete

`inbai inbox list` prints each address and account id, separated by a tab. It leaves out the operator and service accounts.

- The account id is the `<inbox-id>` the commands below take, and the `ACCOUNT_ID` in the agent guides.
- `--limit` sets the page size and `--cursor` asks for the next page. A line that starts with `next` is the cursor to pass back.
- `--json` prints the API response.

`inbai inbox delete alice@example.com` removes that account and the address from the config file. It does not ask first, and it prints the address it deleted. It finds the inbox as the message commands do: see [Which address you can use](#which-address-you-can-use). The server refuses to delete the operator or service account, and the config file is not changed.

Both commands use the operator token.

### inbox generate

`inbai inbox generate --count 10` asks `inbaid` to create `u00000@example.com` through `u00009@example.com`.

- `--prefix` changes the local-part prefix. The prefix plus the five digits may not be longer than 64 bytes. Up to 50 inboxes stop with `400` and the reason. A larger count is a job that fails with the reason in its `error` field, and creates nothing.
- `--domain` names another domain that `inbai domain add --domain` added.

When the server returns a job, the command polls it and prints progress. It records every address it created in the config file. It reports any it skipped because they already exist (`--json` lists them under `existing`). If every address already exists, the command fails.

### inbox allowlist

`inbai inbox allowlist set <inbox-id> ada@example.com example.com` stores a sender allowlist. An entry is one address or one domain. The list holds at most 100 entries.

- `inbai inbox allowlist get <inbox-id>` prints it.
- `inbai inbox allowlist clear <inbox-id>` removes it.

An operator can do this, and so can an agent with `manage` on that inbox.

> [!NOTE]
> The list does not stop mail from arriving. A later message read reports whether the sender matched.

### inbox quota

- `inbai inbox quota get <inbox-id>` prints the disk storage quota and current usage in bytes.
- `inbai inbox quota set <inbox-id> <limit-bytes>` sets the storage cap from 1 byte. `inbai inbox quota set <inbox-id> unlimited` clears it. `0` is refused, because the mail server cannot hold a cap of 0 bytes. See [What 0 means for each limit](install.md#what-0-means-for-each-limit).

New inboxes receive the server's product default of 100 MiB unless `--quota-bytes` is passed to `inbai inbox create` or `INBAI_STORAGE_QUOTA_BYTES` is changed on `inbaid`. An operator or an agent with `manage` on that inbox may change the quota.

An agent may set it from 1 byte up to the server default and may not clear it. When the server default is `unlimited`, neither limit applies. See [Storage quota](agents.md#storage-quota).

## message send and message list

`inbai message send` submits one plain-text message as the address of an inbox. `inbaid serve` must be running.

```sh
inbai message send --from alice@example.com --to bob@example.com --subject hello --body 'hello'
inbai message list alice@example.com
inbai message get alice@example.com <message-id>
```

Delivery to another server still depends on the DNS records from `domain add` and on Stalwart accepting the message.

`message list` and search show the Inbox folder only. Mail that the mail server files as spam is not shown.

### Which address you can use

The message commands and `inbox delete` look the address up in the `inboxes` map of the config file, which `inbox create` and `inbox generate` fill. When the address is not there, they ask the server for its inboxes, 100 at a time. So an inbox that an agent, another machine or an earlier config created works too. They do not add it to the config file. With an agent's credential, the server lists only the inboxes the agent has a grant on.

- A bare local part such as `alice` stands for `alice@` and the config domain, the way `inbox create` reads it. So `inbai message list alice` and `inbai message list alice@example.com` are the same.
- For an inbox that is not in the config file, `message list`, `message get` and `message attachment` also take its id from `inbai inbox list`. The commands that send or delete do not, because a word that was meant as a name could then stand for another inbox. Give them the address.
- When a word is the id of one inbox and the name of another, in any domain, the command stops and asks for the full address.
- In IMAP mode, an account is listed with the address it logs in with. When that is in another domain than the config domain, give the full address, because a short name stands for the config domain.
- In IMAP mode, two accounts can be listed with the same address, for example when both log in with it. A command that is given that address stops. Give the commands that read the id. The commands that send or delete cannot tell the two apart.
- One case does not stop: when the id of one of the two accounts is the name part of their address, such as `alice` for `alice@example.com`, `message list`, `message get` and `message attachment` take that account, given either the id or the address. Both accounts read the same mail. Given the id, they still stop when an account in another domain has the same name part. The commands that send or delete stop.
- An address the server does not list fails with `is not an inbox on this server`, and the error names the full address.
- `inbox quota` takes a short name too, but an address works only for an inbox in the config file. For any other inbox, use its id from `inbai inbox list`.
- `inbox allowlist` takes the account id only.

### Commands and flags

| Command or flag | What it does |
| --- | --- |
| `--attach` | Adds one file. |
| `inbai message list` | Prints the subject and preview, one line for each message. A subject or a preview with a tab, a line break or another character that does not print is printed in quotes, with that character as an escape such as `\t`. The line `next <cursor>` is the cursor for the next page. A subject that starts with the word `next` is in quotes. |
| `--query` | Searches message text. |
| `--limit` and `--cursor` | Page the result. |
| `inbai message get` | Prints one message and each attachment as `blobId` and name. An attachment without a `blobId` has `-` in its place. A subject or a name with a character that does not print is printed as in `message list`. |
| `inbai message attachment --output note.txt alice@example.com <message-id> <blob-id>` | Writes that file, with mode `0600`. A file that is there is replaced. |
| `inbai message reply` | Answers a message. Without `--subject`, the reply gets the original subject. An agent without `read` on the inbox must give `--subject` when `--to` is not the original sender. |
| `inbai message delete` | Removes a message. |
| `--json` | Prints the API document. `message send` and `message reply` print `{"status":"submitted"}`, and `message delete` prints `{"deleted":"<id>"}`. |

Use `--json` in a script. The text of a message is printed as it is, so a line of it can look like any other line of the output, such as an attachment line.

## agent

`inbai agent` creates agents, grants them permissions, and manages their keys. The permissions on an inbox are `read`, `send`, `reply`, `delete`, `manage`, and `owner`.

### Create, grant, and suspend

| Command | What it does |
| --- | --- |
| `inbai agent create ada` | Asks `inbaid` for a client id and a secret. The secret is shown once. |
| `inbai agent credential revoke <client-id>` | Revokes one client credential. Its secret gets no new token, and its access tokens are refused on their next request. |
| `inbai agent grant ada <inbox-id> read` | Records one permission. |
| `inbai agent grant ada '*' inbox:create` | Lets that agent create inboxes it owns, up to its limit. |
| `inbai agent grant ada '*' inbox:provision` | Lets that agent create inboxes and generate them in bulk. |
| `inbai agent revoke ada <inbox-id> read` | Removes one permission. |
| `inbai agent suspend ada` | Stops that agent from exchanging a secret or using an access token. |
| `inbai agent resume ada` | Lifts the suspension. |

The inbox id for `inbox:provision` is `*`. A read grant does not include it.

After `inbai agent resume ada`:

- The agent's secret works again, and so does an access token it got before the suspension, until that token expires.
- Grants are unchanged.
- A webhook the suspension disabled stays disabled, and the agent creates a new one.

Resuming an agent that is not suspended succeeds. `--json` prints the result. All six commands use the operator token. How to replace a secret is in [Agent credentials](agents.md#replace-a-client-secret).

`inbai agent create` and `inbai agent key create` take a name of 1 to 64 characters of `a-z`, `0-9`, `.`, `-`, and `_` that starts and ends with a letter or digit. They refuse any other name and never change it. `inbai agent create` also refuses the names `operator` and `anonymous`, and those that start with `agent-`, which registration uses.

### Agent keys

`inbai agent key create ada` issues an agent key for a client that cannot exchange a secret and prints it once. `--label` adds display text.

- `inbai agent key list ada` prints each key's id, creation time, last use, state, and label, never the key.
- `inbai agent key revoke <key-id>` revokes one key; the next request with it is refused.

An agent holds at most ten keys that are not revoked. The key commands need `inbaid` to have a database and use the operator token.

The REST equivalents, and how to hand the credential to an agent without giving it the operator token, are in [Agent credentials](agents.md).

### Reconnect

`inbai agent reconnect <agent>` prints a reconnect code once. Entered where the connect code goes, it gives that existing agent a new key or connection and makes no agent.

- It works once, for 15 minutes, also while registration is off.
- `--json` prints the API response.
- The command uses the operator token and needs what registration needs.

When to use it is in [Agent credentials](agents.md#reconnect-an-agent).

### List agents

`inbai agent list` prints each agent's id, registration time, state, number of owned inboxes, and label, one per line.

- It lists agents with a client credential, a key, a registration, or a sign-in connection, and leaves out the operator.
- A label or id with a control character is printed quoted and escaped.
- `--limit` and `--cursor` page the list, and a line that starts with `next` is the cursor to pass back.
- It needs `inbaid` to have a database.

### Delete an agent

`inbai agent delete ada` removes the agent with its credentials, keys, connections, grants, and webhooks, and prints `Deleted ada`. It does not ask first.

- An agent that owns an inbox is not deleted: the error names those inboxes, and you delete them first.
- `--json` prints `{"deleted":"ada"}`.
- The command uses the operator token. What goes and what stays is in [Agent credentials](agents.md#delete-an-agent).

## connect-code

`inbai connect-code` controls the connect code that agents register with. What a code does is in [Agent credentials](agents.md#connect-code).

| Command | What it does |
| --- | --- |
| `inbai connect-code rotate` | Makes a new connect code and prints it once. The earlier code stops working, and agents that registered with it keep working. |
| `inbai connect-code off` | Refuses every code until `inbai connect-code on`. |
| `inbai connect-code limit <n>` | Sets how many agents may register. The default is 100. `0` lets no agent register, and `unlimited` is no limit. See [What 0 means for each limit](install.md#what-0-means-for-each-limit). |
| `inbai connect-code status` | Prints whether registration is on, when the code was made, the number of registered agents and the limit, and how many codes were refused. It never prints a code. |

`--json` prints the API response. Every connect-code command uses the operator token and needs `inbaid` to run with PostgreSQL and the Stalwart backend.

## connection

`inbai connection list` prints each connection a hosted MCP client made by signing in. What a connection is, is in [Agent credentials](agents.md#sign-in-clients).

Each line has one connection: its id, agent, client host, creation time, last use, and state.

- `--agent` keeps one agent's connections.
- A host with a control character is printed quoted and escaped.
- `--limit` and `--cursor` page the list, and a line that starts with `next` is the cursor to pass back.

`inbai connection revoke <connection-id>` revokes one. The client's next call and next refresh are refused, and the agent stays.

`--json` prints the API response. Both commands use the operator token and need `inbaid` to have a database.

## audit

`inbai audit` prints actions that:

- created or registered an agent
- created or revoked a connection
- issued or revoked an agent key
- changed the connect code or refused one
- granted or revoked a permission
- suspended or resumed an agent
- created or deleted an inbox
- shared an inbox or took a share back
- issued or used a reconnect code
- set a sender allowlist or a storage quota
- added, opened, or closed a mail domain
- changed or ran retention

| Flag | What it does |
| --- | --- |
| `--after` | Asks for rows after an id. |
| `--limit` | Sets the page size. |
| `--json` | Prints the API response. |

A line that starts with `next` is the id to pass back. The command uses the operator token.

A secret is not written in the log. An actor or target with a control character is printed quoted and escaped.

## retention

`inbai retention` prints how many days the server keeps mail.

| Command | What it does |
| --- | --- |
| `inbai retention --days 14` | Changes the period and writes it into the config file. |
| `inbai retention --days 0` | Keeps mail. See [What 0 means for each limit](install.md#what-0-means-for-each-limit). |
| `inbai retention --inbox <id> --days 7` | Sets one inbox and leaves the server period alone. |
| `inbai retention run` | Deletes mail older than the period now. |

The longest period is 36500 days, about 100 years. A larger number is refused and changes nothing. A larger `retentionDays` in the config file counts as 36500.

`inbaid` also deletes mail older than the period about once an hour. A message with no received time is kept. When one inbox fails, the others are still done, and the server log names the inbox. `inbai retention run` then ends with an error, also when it deleted mail in other inboxes. One hourly run takes at most 10 minutes. The next one begins with the inbox where it stopped. When that inbox alone takes the whole run, the one after that begins with the inbox after it, so one large inbox does not hold back the others. What was deleted before the stop stays deleted.

`inbaid` asks the mail server only for the old mail, so a large number of newer messages does not hold it up. An IMAP search compares whole days. In IMAP mode, `inbaid` therefore asks for a few days more, checks the exact time of each message, and keeps what is too new. There it begins with the messages that came into the inbox first. When the mail server does not delete one, the run ends with an error for that inbox, and the next one begins with the messages after it. When the mail server does not list a group of up to 100 old messages, that group stays, the run goes on with the others and ends with an error, and the next one tries the group again last. When two such groups follow each other, the run ends there, and the next one begins after them.

`--json` prints the API response. The commands use the operator token.

## mcp serve

`inbai mcp serve` speaks MCP on stdin and stdout. The tools and the HTTP endpoint are described in [MCP](../agents/mcp.md).

It gets its credential this way:

- It exchanges `INBAI_CLIENT_ID` and `INBAI_CLIENT_SECRET` for an access token.
- Or it uses `INBAI_ACCESS_TOKEN` (an access token or an agent key) or `INBAI_OPERATOR_TOKEN` when one of those is already set.
- Without any of them it uses the credentials in the config file.

The order is in [MCP](../agents/mcp.md#connect-over-stdio).

> [!WARNING]
> The operator token in that order is for the operator's own use. Configure an agent's MCP client with the agent's client id and secret, or its agent key, as in [Agent credentials](agents.md#an-agents-mcp-setup).

## backup and restore

`inbai backup --file path` writes the inbAI database. `inbai restore --file path` replaces that database with the file.

- With `--file`, both use `INBAI_DATABASE_URL` when it is set, and else `databaseUrl` in the config file, which Docker-mode `inbai init` writes.
- `--config` chooses the file.
- The address is never printed.
- `--json` prints the file path and the event and suppression counts.

The file has no message bodies.

The backup file always gets mode `0600`, also when it replaces a file that others could read. A backup that fails leaves the old file as it was. When the path is a link, the file it points to is replaced. A pipe and `/dev/stdout` work too. When `root` runs the command, the file keeps its owner only when its folder belongs to `root` and no one else can write to the folder. In any other folder, such as `/tmp` or the home of a user, the file belongs to `root`. Two things are not covered by this: a file mounted by itself in a container is written to and keeps its owner, and a pipe gives the backup to whoever reads from it. So as `root`, choose a folder that only `root` can write to. A hard link is split: the other name keeps the old content.

When no new file can be put in place of the old one, `inbai` sets the old file to `0600` and writes into it. That is so in a folder you may not write to, and for a file that is mounted by itself in a container. A backup that fails while it writes then leaves the file cut. When the mode cannot be set, because the file belongs to someone else, the command fails and the file is not changed. It also stops when another file takes the place of the old one in the meantime.

Write the file to a folder that only you can write to. When `inbai` writes into the old file, a program that already had that file open can read the new content. On macOS, access rules (ACLs) that were set on the old file then stay too.

`inbai message attachment --output` writes its file the same way.

`inbai backup --full` copies a whole Docker-mode install to a folder: both databases, `config.json`, the stack folder, and the programs. It stops `inbaid` and Stalwart for the copy and starts them again. `<folder>/bin/inbai restore --full <folder>` rolls the server back to that folder. On a host with the `inbaid` service, both commands read `--config` in `ExecStart=` or `Environment=INBAI_CONFIG=` from the unit to hold the lock file next to the service's config, and stop before they stop `inbaid` when the unit uses `EnvironmentFile=` or names no config file there.

- `--dir` chooses the folder of a full backup.
- `--with-mail` also restores the Stalwart database and `config.json`. Mail that came after the backup is lost.
- `--yes` skips the question a full restore asks.
- `--json` works with `backup --full` and prints the folder and the version. It does not work with `restore --full`.

The steps are in [backup](backup.md).

## Next steps

- [CLI reference](../reference/cli.md): the usage, flags, and examples of every command.
- [Agent credentials](agents.md): how to hand a credential to an agent without giving it the operator token.
- [Domain setup](domain-setup.md): the DNS records mail needs.
- [Troubleshooting](troubleshooting.md): how to read a `doctor` line.
