Status: partial — `inbai upgrade` was run on one public Linux host with systemd, from `v0.1.0-beta.4` to `v0.1.0-beta.6`, without errors. On macOS and on a local trial install it was run only in tests with stand-ins for Docker, systemd and the release download. The rest of this page is current.

# Install

This page covers getting the `inbai` and `inbaid` programs onto a machine, and running `inbaid` as a service. It does not set up a mail server. For that, use the [Quickstart](quickstart.md) (a trial on your computer) or [Run inbAI on a public host](public-host.md) (a real server).

`inbai` is the command-line client for the operator. `inbaid` is the server that agents call over REST and MCP. Both come in one archive.

To install on a server with an AI assistant, paste this into a chat: "Read https://inbai.org/docs/guides/ai-install/ and guide me through installing inbAI on my server, one step at a time." See [Install inbAI with an AI assistant](ai-install.md).

## What you need

| Item | What you need |
| --- | --- |
| Memory | 4 GB is what was tested. The whole server stayed under 1 GB there while it sent 100 messages. 2 GB is about twice that, but 2 GB was not tested. |
| Disk | At least 5 GB free, plus room for stored mail. Install and `inbai init` used about 1.9 GB of it. The 5 GB is a suggestion, not a tested limit. |
| CPU type | `amd64` or `arm64`. Releases are built for both. Only `amd64` was tested. |
| Docker | Docker Engine with the Compose plugin, so that `docker compose` works. `inbai init` runs it. |
| Operating system | Linux, or macOS for a trial. A public host must be Linux. See the table below. |

These numbers come from one server, measured on 2026-12-19 with inbAI 0.1.0-alpha.8 and a build of `main`. It had Ubuntu 26.04 LTS, `amd64`, 2 vCPU, 4 GB of memory, and no swap. It had Docker 29.10.2 with Compose v5.8.1, which `install.sh --docker` installed. It ran in local mode.

What was measured there:

- **Memory:** the running stack (Stalwart, PostgreSQL, and `inbaid`) added about 300 to 400 MB to the fresh server. The whole server stayed under 1 GB while it sent 100 messages with a 133 KB attachment each.
- **Disk:** install plus `inbai init` used about 1.9 GB. The Docker images are about 1.1 GB of that. 100 messages of about 135 KB added about 180 MB.

These were not measured: a server with 1 GB or 2 GB of memory, `arm64`, and public mode, which adds Caddy as a third container.

## Where each one runs

| System | `inbai` and `inbaid` | A public mail server |
| --- | --- | --- |
| Linux (`amd64`, `arm64`) | Yes. | Yes. This is the supported server. |
| macOS (`arm64`, `amd64`) | Yes. | No. Use it for a trial and as a client. |
| Windows (`amd64`) | A release archive is published. | No. The install script and this guide do not cover Windows. |

Docker mode `inbai init` needs Docker with the Compose plugin on whichever machine runs it. `inbai init --public` needs a Linux host. The reasons are in [Run inbAI on a public host](public-host.md#ports).

## Ways to install

| Way | Systems | Use it when |
| --- | --- | --- |
| [Install script](#install-script) | Linux, macOS | You are setting up a Linux server. |
| [Homebrew](#homebrew) | macOS, Linux | You already use Homebrew. |
| [Release archive](#release-archive) | All | You want to download and check the files yourself. |
| [Build from source](#build-from-source) | Where Go runs | You are changing the code. |

### Install script

```sh
curl --fail --location --proto '=https' --tlsv1.2 -o install.sh https://raw.githubusercontent.com/keystonelabs-hub/inbai/main/packaging/install.sh
less install.sh
sh install.sh
```

Read the script before you run it. It installs the newest release of `inbai` and `inbaid` into `/usr/local/bin`. It uses `sudo` only when that directory is not writable. It installs only the two programs, and checks for Docker.

| Flag | Environment variable | Effect |
| --- | --- | --- |
| `--version X.Y.Z` | `INBAI_VERSION` | Install that release instead of the newest. |
| `--prefix DIR` | `INBAI_PREFIX` | Install into `DIR` instead of `/usr/local/bin`. |
| `--docker` | | On Linux, install Docker Engine with Docker's official convenience script when Docker is missing. |
| `--dry-run` | | Print every action without downloading the release, writing, or running anything privileged. It looks up the newest version unless `--version` is given. |

To see the plan first, run `sh install.sh --dry-run`.

What the script does:

- Stops on an operating system other than Linux and macOS, and on an architecture other than `amd64` and `arm64`.
- Downloads the archive `inbai_<version>_<os>_<arch>.tar.gz` and `checksums.txt` over HTTPS (TLS 1.2 or newer).
- Compares the archive's SHA-256 with its line in `checksums.txt` before it extracts anything. A mismatch, or a missing line, stops the script and installs nothing. The checksum file comes from the same release as the archive, so this detects a damaged or incomplete download. It does not detect a compromised release.
- Checks for Docker Engine and the Compose plugin. When they are missing, it prints the next step and still installs the programs. It installs Docker only with `--docker`, and then it downloads Docker's script to a temporary file and runs that file.

Expected on a first install: the last lines are `installed inbai and inbaid <version> in /usr/local/bin` and `Next: inbai init --public --domain <your-domain>`. On Linux, a third line follows: `To run inbaid as a service, see docs/guides/install.md.` On macOS the output ends after the two lines. That `Next` line is for a public server. For a trial on a Linux computer, follow the [Quickstart](quickstart.md) instead.

When `inbai` is already in the install directory, the script says that it upgrades. It prints `upgrading inbai <old> to <new>` before the download. The last lines on Linux are:

```text
Upgraded inbai and inbaid from <old> to <new>.
Next: inbai init (applies this version's settings)
On a public host, init also restarts the inbaid service. On any other install, restart inbaid yourself.
```

On macOS the last line is `If inbaid serve is running, stop it and start it again.` When the script cannot read the old version, it prints `(unknown version)` in its place. When the old and the new version are the same, it says `reinstalling` and `Reinstalled` instead. The next steps are in [Upgrade with the install script](#upgrade-with-the-install-script).

### Homebrew

```sh
brew install keystonelabs-hub/tap/inbai
```

This installs both programs.

### Release archive

1. Open [GitHub Releases](https://github.com/keystonelabs-hub/inbai/releases) and download the archive for your system, and `checksums.txt`. Archives are named `inbai_<version>_<os>_<arch>.tar.gz`. On Windows the archive is a `.zip`.
2. Print the archive's SHA-256 and find its line in `checksums.txt`. The two values must be equal.

   ```sh
   sha256sum inbai_<version>_linux_amd64.tar.gz
   grep inbai_<version>_linux_amd64.tar.gz checksums.txt
   ```

   On macOS, use `shasum -a 256` in place of `sha256sum`.
3. Extract the two programs and put them on your `PATH`:

   ```sh
   tar -xzf inbai_<version>_linux_amd64.tar.gz inbai inbaid
   sudo install -m 0755 inbai inbaid /usr/local/bin
   ```

### Build from source

You need Go 1.27.5 or newer, and `make` on macOS or Linux.

```sh
make build
```

The programs are `bin/inbai` and `bin/inbaid`. The other `make` targets (`test`, `lint`, `fmt`, `docs-check`) are checks for contributors. `lint` needs `golangci-lint`. See [development](../contributing/development.md), which also has the Windows commands.

### Check the install

```sh
inbai version
inbaid version
```

Expected: one line each, the command name and the release version. A build from source prints `0.0.0-dev`.

## Run inbaid as a service

On a public host, `inbaid` must keep running and start again after a reboot. On a Linux host with systemd, `inbai service install` does that. `inbai init --public` already runs it, so after `init` you usually have nothing to do. Run it yourself when `init` said it could not install the service, or after you moved `inbaid`.

Run it as the user that ran `inbai init`, after `init` has written `config.json`. That user must be root or able to use `sudo`:

```sh
inbai service install
```

`inbai service install` does the following:

- Installs the unit files `packaging/systemd/inbaid.service` and `packaging/systemd/inbaid.socket` unchanged.
- Always writes a drop-in that sets `User=`, `INBAI_CONFIG`, and `BindReadOnlyPaths=` with the files `inbaid` may read in a home folder. It adds `ExecStart=` when `inbaid` is not at `/usr/local/bin/inbaid` or the `apiUrl` in `config.json` is an `http` loopback address with a port, other than `http://127.0.0.1:8787` (it then adds `--addr` with that address, which is also where `init --public` points Caddy).
- Always writes a drop-in for the socket that sets `ListenStream=` to that address, or to `127.0.0.1:8787`.
- Makes an empty lock file next to `config.json`, `config.json.lock`, that only you and root can open.
- Runs `systemctl daemon-reload`, enables both units, stops `inbaid`, starts the socket, and starts `inbaid`. When systemd holds the address already, it only restarts `inbaid`.
- Waits up to 30 seconds for `inbaid` to answer on `/healthz`.

systemd holds the port, also while `inbaid` restarts. A client that connects then waits until `inbaid` answers. `sudo systemctl stop inbaid` stops `inbaid` until the next connection, which starts it again. To keep it stopped, run `sudo systemctl stop inbaid.socket inbaid`, and later `sudo systemctl start inbaid.socket inbaid`. `inbai backup --full`, `inbai restore --full`, `inbai upgrade`, and `inbai service install` hold the lock file while they work, and an `inbaid` that starts waits for them before it opens the database. Its log says so.

If another program listens on the address, `inbai service install` stops and says so. If a file cannot be written, the change to the socket fails, or you press Ctrl-C or lose the SSH session, it puts the units of an install from before back as they were. When `sudo` asks for a password, it cannot do that after the SSH session closed, and `inbaid` can stay stopped. Run `inbai service install` again then.

On a host with this service, `inbai` sends a token or a client secret to an `http` address of that host only when systemd holds that address for `inbaid`. So `inbai` does not work there with a second `inbaid` on another port, or with a tunnel to a local port. Give `inbai` the `https` address of the other `inbaid`, or run it and `inbai` on a host without the service.

This covers the systemd service. `inbaid serve` in a terminal, Linux without systemd, macOS, and the Compose stacks open the port when `inbaid` starts.

The unit runs `inbaid serve` after Docker and the network, restarts it five seconds after a failure, and restricts what the process can do. `inbaid` sees `/home`, `/root`, and `/run/user` as empty folders except for its own files, cannot open the Docker socket or any other Unix socket, and writes no files.

`inbai service install` finds the files `inbaid` needs from `config.json`: the config itself, and for a PostgreSQL of your own the password or certificate files that its address uses. It also allows Unix sockets when that PostgreSQL listens on one. What you set in an override of your own, it does not see. If you name a file in a home folder there, such as `INBAI_IMAP_ACCOUNTS`, add a line for it: `BindReadOnlyPaths=/home/ops/accounts.json`. If you set `INBAI_DATABASE_URL` to a Unix socket there, add `RestrictAddressFamilies=AF_UNIX`.

If your PostgreSQL can listen on TCP, such as `127.0.0.1`, use that rather than a Unix socket. The unit sets which paths `inbaid` can see when `inbaid` starts. With a Unix socket, run `sudo systemctl restart inbaid` after each restart of Docker, so that they are set again.

For the same reason, `inbaid` keeps seeing the old version of a file that `BindReadOnlyPaths=` names when you replace it. Many editors replace the file when they save. Restart `inbaid` after you change one.

Add `--dry-run` to see the files and commands without changing anything. The options are in [the CLI guide](cli.md#service).

Expected: `inbaid runs as the systemd service inbaid and starts at boot.` If it prints that `inbaid` did not answer, read the log with `journalctl -u inbaid -e`. The usual causes are the PostgreSQL and Stalwart containers not running, and a config that is missing a service API key (the message says to run `inbai init`).

### Config on a shared server

Use a server that you share only with people you trust, because this does not protect the [ports](cli.md#ports).

On a Linux server that other people or programs also use, keep `config.json` in a folder outside the home folders, such as `/etc/inbai`, so that the service needs no file from a home folder. The user that `inbaid` runs as owns the folder and the file. After `inbai init`, run this as that user:

```sh
sudo install -d -m 700 -o "$USER" /etc/inbai &&
  install -m 600 ~/.config/inbai/config.json /etc/inbai/config.json &&
  inbai service install --config /etc/inbai/config.json
```

Check that `inbaid` answers:

```sh
inbai service status --config /etc/inbai/config.json
```

When `inbai service install` ended without an error and the check shows `/healthz: ok`, delete the old files:

```sh
rm -f ~/.config/inbai/config.json ~/.config/inbai/config.json.lock
```

Keep the `stack` folder in `<config-dir>`: the config still points to it. From now on, pass `--config /etc/inbai/config.json` to `inbai`, or set `INBAI_CONFIG` to that path in your shell. Run `inbai` as your user, not with `sudo`. A command that changes the config, or installs the service, stops when root runs it and the config belongs to another user. It exits 2, changes nothing and says `/etc/inbai/config.json belongs to <user>. Run this command as <user>, without sudo.` See [troubleshooting](troubleshooting.md#a-command-says-the-config-belongs-to-another-user).

`inbai init` needs `--config /etc/inbai/config.json` or `INBAI_CONFIG` too. Without them it finds no config in `<config-dir>`, sees that the `stack` folder belongs to a finished install, and stops before it changes anything. Do not answer with `--new-install`: that replaces the API key and the operator password of the install that runs, and `inbaid` can then delete mail that is older than 30 days. See [When init does not find the config](cli.md#when-init-does-not-find-the-config).

Keep the password and certificate files of a PostgreSQL of your own, and `inbaid` itself, outside the home folders too.

### By hand

Use this on a host where you cannot run `inbai service install`, or to see what it does. Run these steps as a user who can use `sudo`.

1. Download the units:

   ```sh
   for unit in inbaid.service inbaid.socket; do
     sudo curl --fail --location --proto '=https' --tlsv1.2 -o /etc/systemd/system/$unit https://raw.githubusercontent.com/keystonelabs-hub/inbai/main/packaging/systemd/$unit
   done
   ```

2. Tell the unit which user owns the config. The unit's defaults are `User=inbai` and `/home/inbai/.config/inbai/config.json`. Open an override:

   ```sh
   sudo systemctl edit inbaid
   ```

   Set the user that ran `inbai init` and the absolute path of its `config.json`, twice, and the path of the lock file beside it. For a user named `ops`:

   ```ini
   [Service]
   User=ops
   Environment=INBAI_CONFIG=/home/ops/.config/inbai/config.json
   BindReadOnlyPaths=
   BindReadOnlyPaths=/home/ops/.config/inbai/config.json
   BindReadOnlyPaths=/home/ops/.config/inbai/config.json.lock
   ```

   The unit hides `/home` and `/root` from `inbaid`. `BindReadOnlyPaths=` shows it those two files, and the empty line before it removes the unit's default path. If `/home` is a link to another folder on your server, write this path with `/home`, not with that folder. If you installed with `--prefix`, also override `ExecStart` to the path of `inbaid`, and when that path is in a home folder, add a `BindReadOnlyPaths=` line for it.

   For a config outside the home folders, as in [Config on a shared server](#config-on-a-shared-server), set `INBAI_CONFIG` to that path, keep the empty `BindReadOnlyPaths=` line and leave out the two lines with home paths.
3. As that user, make the lock file beside `config.json`. It must be there before `inbaid` starts:

   ```sh
   install -m 600 /dev/null ~/.config/inbai/config.json.lock
   ```

   If `apiUrl` in `config.json` has another port than 8787, run `sudo systemctl edit inbaid.socket` and set the address. The empty line removes the default:

   ```ini
   [Socket]
   ListenStream=
   ListenStream=127.0.0.1:9000
   ```

   `inbaid` listens on the socket it gets. If your `ExecStart` has `--addr`, it must be the same address, or `inbaid` does not start.
4. Start both and enable them at boot. Stop an `inbaid` that already runs first. Run the same commands after a later change of the address, and then restart every running `inbai mcp serve`:

   ```sh
   sudo systemctl daemon-reload
   sudo systemctl enable inbaid.socket inbaid
   sudo systemctl stop inbaid
   sudo systemctl restart inbaid.socket
   sudo systemctl start inbaid
   systemctl status inbaid
   ```

   Expected: `Active: active (running)`. If it is not, read its output with `journalctl -u inbaid -e`. systemd tries again every five seconds. The usual causes are a wrong `User=` or `INBAI_CONFIG` (the message names the config file that was not found and says to run `inbai init`, also when the file exists but `BindReadOnlyPaths=` does not name it, or says the config is missing a service API key and to run `inbai init`), or the PostgreSQL and Stalwart containers not running.

An override you made with `systemctl edit` is `override.conf`. It is read after the `10-inbai.conf` that `inbai service install` writes, so it wins. Remove it with `sudo systemctl revert inbaid` if you switch to `inbai service install`. An override that has an empty `BindReadOnlyPaths=` line also removes the line for the lock file, so for a config in a home folder it must name both files. `inbai backup --full` and `inbai restore --full` read `--config` in `ExecStart=` and `Environment=INBAI_CONFIG=` from the unit to find that lock file; when the unit uses `EnvironmentFile=` or names no config file there, they stop before they stop `inbaid`.

Keep your own changes in such an override and not in `inbaid.service` itself: `inbai service install`, and every later `inbai init --public`, replaces that file and `inbaid.socket` with the packaged units.

`inbaid` does not call Docker. It reads `config.json` and connects to Stalwart and PostgreSQL on `127.0.0.1`. systemd starts it after the Docker service, but Docker does not wait for the containers to be ready.

The Compose file that `inbai init` writes sets `restart: unless-stopped` on its containers, so Docker starts them again after a reboot. The unit does not start them. See [After a reboot](public-host.md#after-a-reboot), including what to do for an install made by an older `inbai`.

## Change the send limits

`inbaid` ships with four send limits switched on. They are your own server's settings, not a license limit or a plan limit. Any operator can raise them, set them to `unlimited`, or turn sending off.

### Why the limits are on

An agent that loops, or a leaked agent key or connect code, would otherwise send without end. On a self-hosted server nobody upstream stops it for you, and it is your own domain and your own IP address that end up on a blocklist.

A `429` is fixed in a minute by raising a number. A blocklisted domain or IP address takes days or weeks to clear. That is why the defaults are on, and why switching them off is one word.

| What it counts | Default | Variable | What it is for |
| --- | --- | --- | --- |
| Sends per inbox, per UTC day | 500 | `INBAI_QUOTA_INBOX_DAILY` | An agent that loops. |
| Sends per sender domain, per UTC day | 5000 | `INBAI_QUOTA_DOMAIN_DAILY` | A leaked agent key or connect code. |
| Sends per workspace, per UTC day | 20000 | `INBAI_QUOTA_WORKSPACE_DAILY` | The IP address that all your domains share. |
| Sends per recipient domain, per minute | 60 | `INBAI_RATE_RECIPIENT_PER_MINUTE` | Pacing toward one mail provider. Counted for the whole server together, not per inbox. |

Every recipient of an email counts as one send, in `to`, `cc`, and `bcc`. One email goes to at most 50 recipients, and that number cannot be changed. An email that does not fit in a limit as a whole is refused as a whole, so with a limit below 50 the largest email is smaller too.

Mail between inboxes on this server counts only toward the limit per inbox. That is mail to the primary domain or to a domain on `inbai domain list`, with the same name in any letter case. A subdomain of one of them counts as mail to another server. The limit per inbox still stops two agents that answer each other without end.

### Values

Each variable takes one of three kinds of value:

| Value | Meaning |
| --- | --- |
| A whole number | The limit. |
| `unlimited` | No limit. Any letter case works. |
| `0` | Every send that the limit counts is refused. Use `INBAI_QUOTA_INBOX_DAILY=0` as a stop switch: the other three do not count mail between inboxes on this server. |

Anything else, such as a negative number or text, stops `inbaid` at start and names the variable.

### Set a value

The limits are read when `inbaid` starts, so a change needs a restart.

If `inbaid` runs as a systemd service, whether `inbai service install` or [By hand](#by-hand) set it up:

1. Open an override:

   ```sh
   sudo systemctl edit inbaid
   ```

2. Add the variables you want under `[Service]`. If the override already has lines, such as `User=`, `INBAI_CONFIG`, and `BindReadOnlyPaths=` from [By hand](#by-hand), keep them and add only the `Environment=` lines for the limits. This example removes the daily inbox limit and raises the per-minute one. It is the whole override when `inbai service install` set up the service:

   ```ini
   [Service]
   Environment=INBAI_QUOTA_INBOX_DAILY=unlimited
   Environment=INBAI_RATE_RECIPIENT_PER_MINUTE=300
   ```

   After a By hand setup for the user `ops`, the same file reads:

   ```ini
   [Service]
   User=ops
   Environment=INBAI_CONFIG=/home/ops/.config/inbai/config.json
   BindReadOnlyPaths=
   BindReadOnlyPaths=/home/ops/.config/inbai/config.json
   BindReadOnlyPaths=/home/ops/.config/inbai/config.json.lock
   Environment=INBAI_QUOTA_INBOX_DAILY=unlimited
   Environment=INBAI_RATE_RECIPIENT_PER_MINUTE=300
   ```

3. Restart it:

   ```sh
   sudo systemctl restart inbaid
   ```

If you run `inbaid serve` yourself, set the variables in that shell and start it again:

```sh
INBAI_QUOTA_INBOX_DAILY=unlimited inbaid serve
```

To go back to the defaults, remove the lines and restart.

### Check the values

Copy `operatorToken` from `config.json` into `INBAI_OPERATOR_TOKEN`, as [Use the token](agents.md#use-the-token) says. The URL is the default address; use your own if `inbaid` listens elsewhere.

```sh
export INBAI_OPERATOR_TOKEN='the-operator-token'
curl -s -H "Authorization: Bearer $INBAI_OPERATOR_TOKEN" http://127.0.0.1:8787/v1/me
```

Expected: after the example above, `inboxDailySends` is `2147483647` and `domainDailySends` is still `5000`, unless you changed that variable too. They are the per-inbox and per-sender-domain limits. The workspace and per-minute limits are not shown, and the `whoami` tool of [MCP](../agents/mcp.md) shows the same two numbers.

`2147483647` is how `unlimited` shows. It is the largest number the counter can hold.

> [!WARNING]
> With `unlimited` and an open [connect code](agents.md#connect-code), anyone who holds the code can register agents that send from your domain with no ceiling. Keep the limits, or run `inbai connect-code off` to turn registration off.

## What 0 means for each limit

For a limit, `0` means zero: it allows nothing. The word `unlimited` means no limit, in any letter case. Retention is not a limit, and there `0` keeps everything. Set the variables as in [Set a value](#set-a-value).

| Setting | What `0` does | How to say no limit |
| --- | --- | --- |
| The four send limits above | Refuses every send that the limit counts. `INBAI_QUOTA_INBOX_DAILY` counts every send. The other three do not count mail between inboxes on this server. | The word `unlimited`. |
| `INBAI_AGENT_INBOX_LIMIT` | Stops agents from creating inboxes. Inboxes that an agent already owns stay. An agent that registered with the connect code keeps the limit in force when it registered, so a later `0` does not stop that agent. | The word `unlimited`. |
| `INBAI_STORAGE_QUOTA_BYTES` | Stops `inbaid` at start, because the mail server cannot hold a cap of 0 bytes. The message says to write `unlimited`. | The word `unlimited`. New inboxes get no storage cap. |
| One inbox's storage quota: `inbai inbox quota set <inbox-id> <limit-bytes>`, or `limitBytes` over REST | Refused with `400`, for the same reason. The cap stays as it was. | The word `unlimited`, or `"unlimited"` over REST. An agent may clear the cap only when the server has no default cap. |
| How many agents may register: `inbai connect-code limit <n>`, or `limit` over REST | No agent can register. Agents that already registered stay. | The word `unlimited`, or `"unlimited"` over REST. |
| `INBAI_RETENTION_DAYS` (IMAP mode) | Keeps mail. | Not a limit: `0` keeps all mail. |
| Mail retention of the server or one inbox: `inbai retention --days <n>` | Keeps mail. | Not a limit: `0` keeps all mail. |
| `INBAI_EVENT_RETENTION_DAYS`, `INBAI_DELIVERY_RETENTION_DAYS` | Keeps every event, or every webhook delivery. | Not a limit: `0` keeps them all. |

The longest retention period is 36500 days, about 100 years. `inbaid` does not start with a larger number in one of these three variables, and `inbai retention --days` refuses it.

`inbaid help serve` gives the same meaning next to each variable.

## Limits on mail from the internet

Stalwart also limits mail that arrives from the internet. These limits protect your server from a sender that floods it. They are not the send limits above.

| Limit | Default |
| --- | --- |
| Messages from one sender domain to one recipient address | 100 an hour |
| One remote IP address | 5 a second |

A sender that goes over a limit gets a temporary "try again later" answer. A mail server tries again, so the mail is delayed, not lost. Mail that you send through inbAI is not counted against the first limit. Stalwart keeps these counts in memory, so they start again from zero when the Stalwart container restarts. `inbai init` restarts it.

Both limits are settings in Stalwart, its inbound throttles, and you change them there. `inbai init` writes the defaults on a new install. On an install from before this change, the next `inbai init` raises the first limit from 25 to 100 an hour. It does that when the stored value is 25 an hour and the rest of that throttle is unchanged, also when you set 25 yourself. Any other value stays. To keep a lower limit, set a number other than 25.

## Upgrade

Read the **Upgrade:** lines in the [changelog](../../CHANGELOG.md) for every version you skip. Then run this on the server, as the user that ran `inbai init`:

```sh
inbai upgrade
```

It shows a plan and asks first. Then it downloads the newest release and checks it, makes a [full backup](backup.md#back-up-an-install-made-by-inbai-init), replaces `inbai` and `inbaid`, and runs `inbai init`, which keeps every stored setting. When `inbaid` is a systemd service without an active `inbaid.socket`, `init` adds the socket. Mail pauses for a short while during the backup. When systemd runs `inbaid`, it waits until `inbaid` answers and runs `inbai doctor`. Otherwise it says how to start `inbaid` again. The `init` step ends with a shorter `Do next` than a first install, as in [Run init again](cli.md#run-init-again).

- `--dry-run` prints the plan and changes nothing.
- `--version X.Y.Z` installs that release. It does not go back to an older one.
- `--yes` skips the question.
- `--no-backup` skips the backup. There is no one-command rollback then.

If a step fails, the command says what state the server is in. Wait a minute before you run it again: the name of the backup folder holds the minute, and the command does not write into a folder that exists. If the new version does not work, see [Roll back an upgrade](backup.md#roll-back-an-upgrade).

### Upgrade with the install script

`inbai upgrade` does not work for these installs. Upgrade them by hand:

- `v0.1.0-beta.3` and older, which do not have the command
- an install from Homebrew
- an install made with `--url` or `--no-docker`

You can also use these steps in your own scripts.

1. Back up first. See [Backup](backup.md). `inbai backup --full` needs the Docker stack, and `v0.1.0-beta.3` and older do not have it.
2. Install the newer programs the same way you installed the old ones. The [install script](#install-script) replaces both in place. With Homebrew, run `brew upgrade inbai`.
3. Run `inbai init`, as the user that ran it the first time. It needs no flags, and a public host stays public. If you set up inbAI with `--url` or `--no-docker`, give that flag and `INBAI_RECOVERY_PASSWORD` again. `init` keeps your domain, accounts, passwords, operator token, and retention period, and it adds any Stalwart permission or setting that the new version needs. A flag you leave out keeps its stored value. A flag you give changes it, and `init` prints one line that says what changes.
4. Restart `inbaid`, unless `init` did it. On a public host, `init` restarts the `inbaid` service and prints `+ sudo systemctl restart inbaid`. When the service uses this config and has no active `inbaid.socket`, as after an older version, `init` adds the socket on any install and prints `+ sudo systemctl start inbaid`. Otherwise, restart it yourself: `sudo systemctl restart inbaid`, or stop `inbaid serve` and start it again.

Upgrading Stalwart and the other containers is in [Run inbAI on a public host](public-host.md#upgrade-stalwart).

## Uninstall

Remove the service first, then the programs. `inbai service uninstall` stops and disables the service and removes the unit and its `10-inbai.conf` drop-in:

```sh
inbai service uninstall
sudo rm /usr/local/bin/inbai /usr/local/bin/inbaid
```

This leaves the containers, their volumes, and `config.json`. To remove those, see [Stop and remove the stack](public-host.md#stop-and-remove-the-stack).

## Config directory

`inbai init` writes `config.json` into the `inbai` folder of your user config directory. These docs call that folder `<config-dir>`:

| OS | `<config-dir>` |
| --- | --- |
| Linux | `$XDG_CONFIG_HOME/inbai`, or `~/.config/inbai` when that variable is unset |
| macOS | `~/Library/Application Support/inbai` |
| Windows | `%AppData%\inbai` |

`inbai` and `inbaid serve` read the same file. `--config` chooses another path. Without `--config`, the environment variable `INBAI_CONFIG` does, when it is set and not empty. `sudo` normally drops the variable, so pass `--config` with `sudo`. The file mode is `0600`, and a folder that `init` creates gets mode `0700`. The file holds the service API key, the operator token, and, in Docker mode, the operator password and the database URL. Do not commit it and do not give it to an agent.

In Docker mode, `init` also writes the Compose files into `<config-dir>/stack`. `inbai init` overwrites `compose.yaml`, `entrypoint.sh`, `initdb/01-inbai.sql`, `.env` and, with `--public`, `Caddyfile` in that folder on every run, so do not edit them. `--stack-dir` chooses another folder. During a first run the folder also has a file `first-init`, which `init` removes when it is done.

The operator token and the other settings in the file are explained where they are used. The operator token rules are in [CLI](cli.md) and [Agent credentials](agents.md).
