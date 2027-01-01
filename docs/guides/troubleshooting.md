Status: current — `inbai doctor` reports DNS, reverse DNS, port 25, TLS, blocklists, and whether agent registration is on. `inbaid` writes one JSON line per request, and Stalwart writes its log to the container log. Common relay, init, and startup errors are covered below.

# Troubleshooting

## inbai doctor

`inbai doctor` is the first check when mail does not flow. It reads the zone file from the server named in the config file and compares it with what this machine can see.

```sh
inbai doctor
```

Each check line is `ok` or `fix`, apart from the `not checked` lines and the `optional` DNS lines. A `not checked` line counts as passed: a `Blocklist` line for an IPv6 address, and an `Address` or `API address` line when `doctor` cannot know this server's address. The command exits 0 when no check line is a `fix`.

A `Mail server: warning` line is not a `fix` either, and it does not change the exit code.

The last line, `Registration`, is not a check: it is neither `ok` nor `fix`, and it does not change the exit code.

After you publish DNS records, run `inbai doctor --wait 30m` to keep checking until no check line is a `fix`.

| Line | A fix means |
| --- | --- |
| `Domain` | Run `inbai domain add --domain <domain>`. Stalwart does not have the domain configured. |
| `DKIM` | The zone has no DKIM record yet, because Stalwart makes the keys in the background after it creates a domain. Run `inbai doctor` again in a minute. If the line stays, run `inbai domain add --domain <domain>` and check the output. |
| `Address` | Publish an `A` or `AAAA` record for the mail host. `the A record points to` names an address that is not this server's: change the `A` record to this server's address. `the lookup failed` means the DNS query itself failed, not that the record is missing. `not checked` says why `doctor` cannot know this server's address. Name it with `--address`. |
| `DNS` | Publish the quoted MX or TXT record. TXT is where SPF, DKIM, and DMARC live. An `optional` DNS line is a note, not a fix. `inbai domain add --domain <domain>` prints the `Host` and `Value` to type into your DNS provider's panel. |
| `PTR` | Ask the host's IP provider to set reverse DNS to the mail hostname. |
| `Port 25` | Allow inbound TCP 25 from the internet to the mail host. |
| `API address` | Shown when `config.json` has an `https` `publicUrl`. Publish an `A` record for the API host name with the server's public IPv4 address. Remote MCP clients need IPv4. `the A record points to` and `not checked` mean the same as on the `Address` line. |
| `TLS`, with an `https` `publicUrl` | The API host name must present a certificate public clients trust. After `inbai init --public`, Caddy obtains one once the `A` record resolves and inbound TCP 80 and 443 reach the host. `docker compose -f <config-dir>/stack/compose.yaml logs caddy` shows why it has not. |
| `TLS`, without an `https` `publicUrl` | The check is on port 443 of the mail host, and the certificate Stalwart generates does not pass. A local trial keeps this line as a fix. |
| `Blocklist` | The address is listed: request removal before sending mail. The list refused the query: check that list from a public resolver. `the lookup failed`: the DNS query to the list itself failed. It does not say the address is listed. |
| `Inbox names` | An inbox has `+` in the part of its address before the `@`. It was created before `+` was refused in names, and it never gets its own mail: mail for `name+tag@` is delivered to `name`. Delete it with `inbai inbox delete <address>` and create it under another name. `doctor` deletes nothing. |
| `Mail server` | Never a fix. The line is there when `config.json` was written before `init` stored `stalwartCertSha256`, so `inbaid` cannot check that it talks to the mail server it set up. Mail works as before. Run `inbai init` again with the same domain and flags, then restart `inbaid`. `inbai upgrade` does both on a server with the systemd service. `doctor` does not see `INBAI_TLS_INSECURE` of the running `inbaid`, which turns the check off. Once the value is stored, `inbaid` says so on stderr when it starts. |
| `Registration` | Not a check: never a fix, and it does not change the exit code or what `--wait` waits for. It says whether anyone with the connect code can register an agent. Run `inbai connect-code off` once your agents are connected. `not checked` says why, for example no token, or no answer from `inbaid` at the API URL. |

`doctor` checks Spamhaus ZEN and SpamCop. It does not send a message.

The fix text for each line is the one `inbai doctor` prints. [Run inbAI on a public host](public-host.md#7-run-the-check) shows a passing report.

When nothing answers at Stalwart's URL after a Docker-mode `init`, `doctor` prints no lines and exits 1. It prints the connection error, the `docker compose ps -a` command for the stack, and says to run `inbai init` again if Stalwart is stopped or `init` was interrupted. See [Init was interrupted](#init-was-interrupted).

## Request logs

`inbaid` writes one JSON object per request to standard error. The fields are `time`, `requestId`, `client`, `method`, `path`, `status`, `durationMs`, and `error` on a failed request.

`client` is the IP address of the caller, so the log holds personal data. It is the peer address, or the right-most `X-Forwarded-For` entry when the peer is loopback, such as the Caddy proxy.

When a proxy on another machine or in a container sits in front of `inbaid`, as in `deploy/compose`, `client` is that proxy's address, and the proxy's own access log has the caller. When that proxy has a public address, every caller behind it shares that address and one count of failed credentials, so 10 failures in a minute give all of them `429` until the minute has passed.

The path has no query string. Headers and bodies are not written, so a token in `Authorization` does not appear.

The response header `X-Request-Id` is the same value. Send that header when you want to choose the ID. Use letters, digits, `.`, `_`, and `-`, up to 64 characters. Quote `requestId` when you report a failed call.

## Read the mail server's log

Stalwart writes its log to the container log, at level `info`. `inbai init` sets this up; on an install from before, run `inbai init` again with the same domain and flags. For a stack that `inbai init` started:

```sh
docker compose -f "<config-dir>/stack/compose.yaml" logs stalwart
```

For the stack in [deploy/compose](../../deploy/compose/README.md), run `docker compose logs stalwart` in that folder, in the shell where its variables are exported. Add `--since 1h` to read the last hour only, or `--follow` to keep reading. Docker keeps at most five files of 10 MB each.

Each line has a time, a level, a short text, and the event name in parentheses. A message Stalwart takes in has lines for the SMTP `MAIL FROM` and `RCPT TO` commands, one when it is queued, and one when it is stored in an inbox. A refused message has a line that says why, such as a recipient that does not exist.

The lines hold mail addresses and IP addresses, so the log holds personal data.

`inbai init` turns off Stalwart's default file log, because the image has no folder for it and Stalwart would warn about it on every start. To keep a file log, give it another path.

## Relay authentication failures

`inbai domain relay` authenticates to Stalwart as `operator@<domain>`, not with the service API key. It uses `INBAI_OPERATOR_PASSWORD` when set, then the operator password Docker-mode `inbai init` stored in `config.json`, then `INBAI_RECOVERY_PASSWORD`. Common failures:

- **Permission denied from Stalwart on `domain relay`:** the operator role on `operator@<domain>` lacks the permissions for the MTA route or its TLS strategy. Run `inbai upgrade`, or `inbai init` again. A rerun of `init` adds any permission a role is missing. Then retry `inbai domain relay`. Docker mode handles recovery mode itself. An external Stalwart must be started in recovery mode first and left afterwards.
- **`domain relay needs INBAI_OPERATOR_PASSWORD` after Docker-mode init:** the config was written by an older `inbai`, which did not keep the operator password. Run `inbai init` again with the same domain. It sets a new operator password and stores it.
- **401 from Stalwart on `domain relay`:** the password does not match `operator@<domain>`. Unset `INBAI_OPERATOR_PASSWORD` to use the stored one, or, after external-mode init, export the value init used as `INBAI_RECOVERY_PASSWORD`.
- **Missing relay password:** `inbai domain relay` reads the upstream SMTP password only from `INBAI_RELAY_PASSWORD`. It is not accepted as a flag.
- **Upstream relay rejects mail:** check `--port` (default `587`), `--implicit-tls` for port `465`, the user name, and the password.
- **Mail bounces at once with `STARTTLS not advertised by host`:** the relay offers no encryption on that port. Use a port that does, or `--allow-unencrypted` only for a relay on a private network.
- **Mail waits in the queue with a TLS error:** the certificate of the relay is not trusted, has expired, or is for another name than `--host`. Use the name in the certificate, or `--allow-invalid-certs` only for a private relay whose certificate is not publicly trusted. Stalwart sends the waiting mail at a later try.

## Init says port 25, 80, or 443 is in use

`inbai init --public` connects to the port on `127.0.0.1` and on each address of the host's network interfaces (IPv4, and IPv6 other than link-local) before it writes anything. If something answers, it stops with `port 25 is already in use on this host`, names the address that answered, and prints a command such as `sudo ss -ltnp 'sport = :25'`.

To fix it:

1. Run that command to see the process.
2. Stop it. It is often a system mail server such as Postfix, or a web server on 80 or 443.
3. Run `init` again.

Nothing was written, so a rerun is safe.

- Port 25 can move with `--smtp-port`, but 80 and 443 cannot, because Caddy needs them.
- A rerun on a host that already has a public install skips this check. `--skip-preflight` skips it too, and Docker then fails on the port instead.

## Init times out

Docker-mode `inbai init` pulls images first and prints Docker's progress. Stalwart then has 5 minutes to answer. When it does not, init prints the Stalwart container's state (for example `stalwart exited with code 2`), then the last 40 lines of the Stalwart log, then the last 15 lines of the PostgreSQL log, and stops. It ends with a hint chosen from those logs:

- **`Permission denied` in the Stalwart log:** a mount is not writable by the container user. Fix the owner or mode of the mounted directory, then run `inbai init` again.
- **`password authentication failed` in the PostgreSQL log:** see the next paragraph.
- **Stalwart exited with neither:** read the Stalwart log above the hint.
- **Anything else:** Stalwart did not answer in time; read both logs.

If PostgreSQL is unhealthy with `Permission denied` on `/docker-entrypoint-initdb.d/`, the shell's umask (077 or 027) made the `initdb` directory unreadable to the container. Run `inbai init` again, which fixes the modes of the `initdb` directory. For the manual stack in `deploy/compose`, run `chmod 755 initdb` and `chmod 644 initdb/*.sql` there.

A common cause of the password failure is a volume left by an earlier install with the same Compose project. Its PostgreSQL database keeps the password it was created with, so Stalwart cannot sign in with the new one. Init prints the exact command to remove those volumes only in this case. It has this form:

```sh
docker compose -p inbai -f "<config-dir>/stack/compose.yaml" down -v
```

That deletes the earlier install's mail, inboxes, and accounts. Run `inbai init` again afterwards.

## Init says Docker Compose is required

Docker-mode `inbai init` runs `docker compose`. When that fails, init stops with:

```text
docker compose is required to start the local stack (<error>); install Docker or pass --url with INBAI_RECOVERY_PASSWORD
```

`<error>` is what Docker said. When Docker is there but the Compose plugin is not, it is `exit status 1: docker: unknown command: docker compose`.

Install Docker Engine with the Compose plugin, then run `inbai init` again. Check it with `docker compose version`. On Linux, `sh install.sh --docker` installs Docker Engine with Docker's official convenience script when Docker is missing. The flag is Linux only. See [Install script](install.md#install-script) and [What you need](install.md#what-you-need).

## Init says a port is already allocated

On a local trial, `inbai init` checks only the recovery port before it starts the stack. See [Init says the recovery port is not free](#init-says-the-recovery-port-is-not-free). The stack takes four ports. When another program holds one of them, `docker compose up` fails. Init prints this line and then Docker's own output:

```text
init: docker compose up: exit status 1
```

Docker's output ends with the address and port it could not take, in the form `Bind for 127.0.0.1:<port> failed: port is already allocated`. The words before that differ between Docker versions.

These are the four ports of the stack and the flag that moves each one:

| Port | Used by | Flag |
| --- | --- | --- |
| `5433` | PostgreSQL | `inbai init --pg-port` |
| `2525` | SMTP | `inbai init --smtp-port` |
| `8443` | Stalwart HTTPS | `inbai init --https-port` |
| `8080` | Stalwart recovery | `inbai init --recovery-port` |

Pick a free port and run `init` again with the same domain:

```sh
inbai init --domain inbai.test --pg-port 5434
```

Port `8787` is not part of the stack. `inbaid` takes it on the host, so a taken `8787` does not stop `init`. It stops `inbaid serve` later, when it starts. Start `inbaid` with another address, for example `inbaid serve --addr 127.0.0.1:8788`, and run `init` again with `--api-url http://127.0.0.1:8788` so that later commands find it.

The `--public` check for ports 25, 80, and 443 is a different case. See [Init says port 25, 80, or 443 is in use](#init-says-port-25-80-or-443-is-in-use). The port table is in [Ports](public-host.md#ports).

## Init says the recovery port is not free

```text
init: the recovery port 8080 is not free: listen tcp 127.0.0.1:8080: bind: address already in use. ...
```

Another program on this host uses the port that init sets up Stalwart through. Init did not sign in there. On a first run, Stalwart was not started. On a rerun, init stops Stalwart to try the port and then starts it again; the end of the message says which of the two happened. Stop that program, or choose a free port and run init again:

```sh
inbai init --domain example.com --recovery-port 18080
```

Init says `something answers on 127.0.0.1:8080, but the Stalwart container of this stack does not run with that port` when Stalwart did not start as it should. Init did not sign in there. Read the log of Stalwart with the command in the message.

Init also stops when it cannot tell whether Stalwart runs, because `docker compose ps` failed or gave an answer that inbai cannot read. Run this in the stack folder to see what it prints:

```sh
docker compose ps --format json stalwart
```

## Init stops because of too little memory

Too little memory has no message of its own. It looks like [Init times out](#init-times-out): `inbai init` waits 5 minutes for Stalwart and then stops. These lines are from a run where the Stalwart container was given too little memory on purpose:

```text
init: Stalwart recovery API did not answer within 5m0s: context deadline exceeded (last error: ...)
stalwart exited with code 137
```

The two logs follow, and the last line is `Stalwart exited; see its log above.`

These are the signs that memory is the cause:

- The state line is `stalwart exited with code 137`. Code 137 means the container was killed, and too little memory is the usual reason.
- The state line is `stalwart is restarting`.
- After init, a container keeps restarting or exits with code 137.

To check, run these on the server:

```sh
free -m
docker stats --no-stream
sudo dmesg | grep -i "out of memory"
```

Expected on a Linux server that is short of memory: little `available` memory in `free -m`, and a kernel line about a killed process from the third command. Add memory or stop other programs, then run `inbai init` again. See [What you need](install.md#what-you-need) for what was measured.

## Outbound port 25 is blocked

`inbai init --public` checks outbound port 25 before it starts. When it looks blocked, init prints this warning and goes on:

```text
outbound port 25 looks blocked over IPv4. Mail to other servers will not be delivered until your provider opens it or you set a relay with inbai domain relay. See "If outbound port 25 is blocked" in docs/guides/public-host.md.
```

Inbound mail still arrives. To send, ask your provider to open outbound port 25, or send through a relay with `inbai domain relay`. See [If outbound port 25 is blocked](public-host.md#if-outbound-port-25-is-blocked) and [Outbound mail](domain-setup.md#outbound-mail).

To see what Stalwart did with a message, read the [mail server's log](#read-the-mail-servers-log).

## Init was interrupted

Docker-mode `inbai init` starts Stalwart in recovery mode, with a one-time admin password, to set up the domain. It then recreates the container in normal mode.

When init is stopped with Ctrl-C or `SIGTERM`, it switches Stalwart back to normal mode before it exits. It exits with code 130 for Ctrl-C and 143 for `SIGTERM`, and it does not write `config.json`. If the switch fails, init says that the Stalwart container may still be in recovery mode.

When init is killed outright, with `kill -9` or a power cut, it cannot switch back. The container keeps running in recovery mode until the next reboot or Docker restart. A recovery-mode container has no restart policy, so after that it stays stopped instead of serving the recovery API. `inbai doctor` then says that Stalwart does not answer.

In every case, run `inbai init` again with the same domain and flags. It starts Stalwart in recovery mode with a new password, finishes the setup, and switches it back to normal mode.

## A command says the config belongs to another user

```text
login: <config-dir>/config.json belongs to <user>. Run this command as <user>, without sudo.
```

You ran the command as root, for example with `sudo`, on the config of another user. A new `config.json` would belong to root, and `inbaid`, which runs as that user, could not read it. So these commands stop with exit code 2 and change nothing: `init`, `upgrade`, `restore --full`, `login`, `inbox create`, `inbox delete`, `inbox generate`, `retention --days` without `--inbox`, and `service install`. Run the command again as that user, without `sudo`. A number instead of a name means that the host has no account with that user id. When the file is not there yet, the message names the folder it would be written to, or the nearest folder that exists.

If the file already belongs to root, a command that you run as yourself says `permission denied`, and `inbaid` does not start. Give the file back to the user that runs `inbaid`:

```sh
sudo chown -h <user> <config-dir>/config.json
```

When root also made the folder, run `sudo chown -h <user> <config-dir>` too. Do the same for `<config-dir>/config.json.lock` when that file is there: a lock file that belongs to root stops `inbai service install`, `inbai backup --full` and `inbai restore --full` with `permission denied`.

If `inbai init` ran with `sudo`, the files in the `stack` folder belong to root too. Run `sudo chown -R <user>` on that folder. If `inbai service install` ran with `sudo`, the service runs as root: run `inbai service install` again as that user.

A backup folder that `sudo inbai backup --full` made belongs to root, so `inbai restore --full` as that user refuses it. Run `sudo chown -R <user>` on the backup folder first. The folders above it must belong to that user or to root.

## Init says the stack belongs to an install

```text
init: the stack in <config-dir>/stack belongs to an install that <config-dir>/config.json does not describe.
```

Init found a finished install but not its config, so it stopped and changed nothing. This happens when the config is in another place, such as `/etc/inbai/config.json`, and init looks in the default one. Give the right file with `--config` or `INBAI_CONFIG`. When the inbaid service uses another config file, the message names it.

If the config is lost, or you want to start over, use `--new-install`. The same goes when an earlier `inbai init` in this folder failed before it wrote the config, and init asks for the flag. Read first what it replaces and how to keep mail older than 30 days, in [When init does not find the config](cli.md#when-init-does-not-find-the-config).

When `--config` (or the default config) belongs to one install and `--stack-dir` points to a folder that already holds another stack, init stops with:

```text
init: <config-dir>/config.json belongs to the stack in <config-dir>/stack, and <other-stack> already holds another stack.
```

Give the config file of `<other-stack>` with `--config` or `INBAI_CONFIG`, or leave out `--stack-dir` to run init for `<config-dir>/config.json`. `--new-install` does not change this. When you moved an install's own `stack` folder to a new path, `--stack-dir <new-path>` sees the same database password and stores the new folder in `config.json`.

## Init says Docker already has data of the project

```text
init: Docker already has data of the project inbai, but <config-dir>/stack has no stack of that project.
```

This host has an install, but its stack is in another folder, so init stopped and changed nothing. This happens when you run init as another user, or with another `--config`, `INBAI_CONFIG` or `--stack-dir`. Give the config file of that install with `--config` or `INBAI_CONFIG`. For a second install on the same host, set `COMPOSE_PROJECT_NAME` to another name and choose ports that are free. `--new-install` does not change this.

When the first `inbai init` of a folder stopped halfway and the project was then started from another folder, or `--new-install` is given on a stack while Docker's containers for the project belong to another folder, the first line is this instead, and the same advice applies:

```text
init: the project inbai in Docker belongs to the stack in <other-folder>, not to the one in <config-dir>/stack.
```

If `<other-folder>` does not exist any more, the message also says what to do when you moved it, and what not to do when you deleted it.

## Everything stopped after a reboot

The stack that `inbai init` writes sets `restart: unless-stopped`, so Docker starts its containers again after a reboot. A stack from an older `inbai` has no policy; run `inbai init` again with the same domain to add it.

Containers stopped with `docker compose stop` or `down` stay stopped. So does a Stalwart container that an interrupted `init` left in recovery mode; see [Init was interrupted](#init-was-interrupted). See [After a reboot](public-host.md#after-a-reboot) for what to check.

## `inbai` gets 401 from `inbaid`

An exported `INBAI_OPERATOR_TOKEN` comes before `operatorToken` in `config.json`, for `inbai` and for `inbaid serve`. When the two processes see different values, every call is `401`. Unset the variable in both shells to use the stored token, or export the same value in both.

## `/mcp` answers 403 Forbidden

`inbaid` checks the `Origin` header on `/mcp`, as MCP requires against DNS rebinding. A request is `403` before its token is read when its `Origin` is neither:

- the origin of the public URL (`publicUrl` or `INBAI_PUBLIC_URL`), nor
- a loopback origin (`localhost`, `127.0.0.1`, or `[::1]`, any port).

A request without `Origin` is not affected. A browser-based MCP client sends `Origin`: open it on `localhost`, or reach `inbaid` through the public URL.

When neither is set, the public URL is `http://` followed by the listen address. See [MCP](../agents/mcp.md).

## A send fails with "mail server refused the request"

A send is `502` with `mail server refused the request: notQueued:` when Stalwart did not queue the message. The rest of the text is Stalwart's reply. `inbaid` removes the stored copy, and the send does not count toward the inbox's quota.

For an email to several recipients, the answer names each address that was refused, and the line in the `inbaid` log gives only the reply code and the number of recipients. When Stalwart refuses only some of them, the send is not an error: the email goes out to the others, and the answer lists the refused ones in [`refused`](../agents/rest.md#cc-and-bcc). In IMAP mode one refused recipient stops the whole email.

| Stalwart's reply | Cause | Fix |
| --- | --- | --- |
| `452 4.4.5 Rate limit exceeded, try again later.` | Stalwart allows 100 messages per clock hour per sender domain and recipient address (25 on an install that has not run `inbai init` since the change). An install set up before this fix counts sends through inbAI too. | Run `inbai init` again with the same domain and flags. The limit then applies only to mail from the internet. |
| `550 5.1.1 Mailbox does not exist.` | The recipient is on a domain this server hosts, and no inbox has that address. | Check the address. |

The [mail server's log](#read-the-mail-servers-log) has a line for a recipient that does not exist.

## A send fails with 503 the mail server is busy

A call is `503` with `the mail server is busy, try again` and a `Retry-After` header when Stalwart still refused it after a few short tries. Stalwart limits how many calls one account makes at the same moment, and `inbaid` uses one account for all of its calls. The refused call changed nothing, so a send with this answer was not sent and does not count toward a quota.

Run `inbai init` again once with the same domain and flags after you upgrade. It lifts that limit for the inbAI accounts, and Stalwart needs no restart. Then retry the call.

## A send fails with 429 send limit reached

A send is `429` when one of four limits is used up. The `detail` names the limit, its value, and when it resets. With the default limits:

| Limit | `detail` |
| --- | --- |
| Sends per inbox per UTC day | `send limit reached: 500 sends a day for this inbox; resets at 00:00 UTC` |
| Sends per sender domain per UTC day | `send limit reached: 5000 sends a day for this sender domain; resets at 00:00 UTC` |
| Sends per workspace per UTC day | `send limit reached: 20000 sends a day for this server; resets at 00:00 UTC` |
| Sends per recipient domain per UTC minute | `send limit reached: 60 sends a minute to example.com; try again in a minute` |
| An email with more recipients than a limit allows | `the email has 12 recipients that count as sends, and the limit is 10 sends a day for this inbox; send it to fewer recipients` |
| Any of the four set to `0` | `sending is turned off on this server` |

The `Retry-After` header gives the whole seconds until the limit resets: to the next 00:00 UTC for a daily limit, or to the next UTC minute. A limit of `0` has no `Retry-After`, and neither has an email with more recipients than the limit. A refused send is not counted, and a send the mail server did not take is given back. A send without a clear answer from the mail server stays counted, because the message may be on its way.

Every recipient in `to`, `cc`, and `bcc` counts as one send. When an email does not fit in what is left of a limit, nothing of it is sent, and the `detail` ends with its number of recipients.

Mail between inboxes on this server counts only toward the limit per inbox, so only that limit can refuse it. That is mail to the primary domain or to a domain on `inbai domain list`.

Raise the limit that you hit, or set it to `unlimited`, and restart `inbaid`. A limit of `0` refuses every send it counts, so check that nobody set it as a stop switch. The steps are in [Change the send limits](install.md#change-the-send-limits).

## "This is not the mail server that inbai init set up"

`inbaid` and `inbai` found another certificate at `stalwartUrl` than the one `inbai init` installed in Stalwart, so they stopped the call. The API answers with `internal error`, and the reason is in `inbaid`'s log. Look at what listens on the port in `stalwartUrl`:

- Another program has the port: stop it, and start Stalwart with `docker compose -f "<config-dir>/stack/compose.yaml" up -d`.
- It is your Stalwart, but its database was deleted or replaced: run `inbai init` again with the same domain and flags, then restart `inbaid`.
- A proxy on this machine answers for a Stalwart you run yourself: set `stalwartUrl` to an address where Stalwart answers itself.

## Requests fail with 401 after `docker compose down -v`

The service API key in `config.json` belonged to the deleted Stalwart database. Run `inbai init` again with the same domain. It sees that Stalwart refuses the key, issues a new one, and saves it. Init also removes the service account's earlier keys from Stalwart, so only the new key works. Then restart `inbaid`. Until you do, its log can also say that this is not the mail server `inbai init` set up, because the new Stalwart has a new certificate.

## Secret too short on startup

`inbaid serve` exits with code 2 when either of these is too short:

- **`INBAI_SIGNING_KEY` is shorter than 32 bytes.** A short signing key lets any agent holding an access token search for the key offline and then mint operator tokens.
- **The operator token is shorter than 32 characters.** The token is `INBAI_OPERATOR_TOKEN`, or `operatorToken` in the config file. A short operator token can be guessed over the network.

Generate a value that passes with `openssl rand -hex 32`. `inbai init` and `inbai login` refuse a shorter `INBAI_OPERATOR_TOKEN` for the same reason. Values that `inbai init` and `inbaid` generate are long enough.

When the database already holds a signing key shorter than 32 bytes, because an older version stored a short `INBAI_SIGNING_KEY`, `inbaid` refuses to start and says so. To fix it:

1. Stop every `inbaid` process.
2. Run `DELETE FROM signing_key;` in the `inbai` database.
3. Start again.

`inbaid` stores a new random key, or the `INBAI_SIGNING_KEY` you set if it is at least 32 bytes. Access tokens issued before that stop working, and each agent gets a new one by exchanging its client secret.

## Signing key mismatch on startup

When `inbaid` has a database (`databaseUrl` in `config.json`, or `INBAI_DATABASE_URL`), it stores the access-token signing key in PostgreSQL. If you also set `INBAI_SIGNING_KEY`, it must match the stored key. A different value stops startup with `signing key does not match the database`. Unset `INBAI_SIGNING_KEY` to adopt the stored key, or set the same value on every replica.

## Next steps

- [Run inbAI on a public host](public-host.md)
- [After a reboot](public-host.md#after-a-reboot)
- [Switch back to a local trial](public-host.md#switch-back-to-a-local-trial)
- [MCP](../agents/mcp.md)
