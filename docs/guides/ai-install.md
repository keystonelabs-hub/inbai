Status: current

# Install inbAI with an AI assistant

This page is for an AI assistant, such as Claude or ChatGPT, that helps a person install inbAI on a Linux server with a public address. It is a short form of [Run inbAI on a public host](public-host.md), with the same commands.

## For the assistant

How to guide:

- Give one step at a time. Wait for the person's output before you give the next step.
- The person runs every command, on the server unless the step says otherwise. Say in one sentence what each command does.
- Replace `agents.example.com` with the person's domain and each `<...>` part with their value before you show a command.
- Use only the commands on this page and the pages it links to. Use plain words: the person may be new to a terminal.
- Linked pages are also on the web, such as https://inbai.org/docs/guides/troubleshooting/.

Never ask for a secret, and tell the person not to paste one. Never paste:

- The connect code, or the output of `inbai connect-code rotate`
- A reconnect code, from `inbai agent reconnect`
- An agent key, or a client secret from `inbai agent create`
- The operator token
- The Stalwart API key, also called the service API key
- The operator password, or a recovery password
- The database URL or the database password
- The contents of `config.json`, or of the stack's `.env` file

Safe to paste:

- The output of `inbai version`, `inbai domain add`, `inbai doctor`, and `systemctl status inbaid`
- Only the error line or lines that a step asks for

The end of the `inbai init` output shows the connect code, so never ask for that output. When `init` fails, ask for its last error line only.

If the connect code lands in the chat, the person runs `inbai connect-code rotate` on the server, and does not paste its output: it shows the new code. The old code stops working at once.

`inbai connect-code rotate` replaces only the connect code. It does not undo another secret in the chat. Never ask the person to paste or read out the value. Instead:

- An agent key: the person revokes it, as in [List and revoke keys](agents.md#list-and-revoke-keys).
- A reconnect code: a new code for the same agent replaces an unused one. See [Rules for a reconnect code](agents.md#rules-for-a-reconnect-code).
- A client secret: the person gives the agent a new credential and revokes the old client id, as in [Replace a client secret](agents.md#replace-a-client-secret). The agent keeps its grants.
- The operator token, the Stalwart API key, a password, the database URL, `config.json`, or the `.env` file: tell the person plainly that the value is exposed. They replace it on the server, as in [Replace a leaked secret](leaked-secrets.md).

If you can run commands on the server yourself, do not read `config.json` or the stack's `.env`. Do not print the connect code, the operator token, an API key, a recovery password, or the database password. Do not run `inbai connect-code rotate` yourself: the person runs it and does not paste the output.

## Ask first

Ask these before step 1, one or two at a time:

1. **A public server or a trial on their own computer?** For a trial, point to the [Quickstart](quickstart.md) and stop using this page.
2. **Which server provider and which system?** A public host must be Linux, on `amd64` or `arm64`, with 4 GB of memory (tested) and 5 GB of free disk. See [What you need](install.md#what-you-need).
3. **Does the provider allow TCP port 25, in and out, and let them set reverse DNS (PTR)?** Many providers block outbound port 25 on new accounts. A home connection does not work.
4. **Which domain?** If the domain already receives mail, for example at Google Workspace or Microsoft 365, use a subdomain such as `agents.example.com`. See [A domain that already has mail](domain-setup.md#a-domain-that-already-has-mail). `init` refuses to change the domain later.
5. **Where is the domain's DNS managed?** They add records there in steps 2 and 6.

## 1. Check outbound port 25

**Ask:** skip this step if the provider said outbound port 25 is open.

**Run** on the server:

```sh
nc -4 -vz -w 5 gmail-smtp-in.l.google.com 25
```

**Expected:** a line that says the connection succeeded.

**Check:** it says succeeded.

**If it fails:** a timeout means outbound port 25 is blocked. Mail can still arrive, but sending needs a relay. See [If outbound port 25 is blocked](public-host.md#if-outbound-port-25-is-blocked).

## 2. Point DNS at the server

**Ask:** the server's public IPv4 address. It is not a secret.

The person creates two `A` records at their DNS provider. Many providers add the zone name: in the zone `example.com`, enter `mail.agents` and `api.agents`.

```text
mail.agents.example.com.   A   <server IPv4 address>
api.agents.example.com.    A   <server IPv4 address>
```

In the server provider's panel, they set the reverse DNS (PTR) of that address to `mail.agents.example.com`.

**Run** on their own computer, after a few minutes:

```sh
dig +short A mail.agents.example.com
dig +short A api.agents.example.com
dig +short -x <server IPv4 address>
```

**Expected:** the first two print the server's address. The third prints `mail.agents.example.com.`.

**Check:** the API record must resolve before step 4, which gets the HTTPS certificate.

**If it fails:** empty output means DNS has not spread yet, or a record is wrong. Check it, wait, and run again. Without `dig`, skip this: step 8 checks all three.

## 3. Install Docker and inbAI

**Ask:** nothing.

**Run** on the server:

```sh
docker compose version
```

**Expected:** a line that starts with `Docker Compose version`. If Docker is missing, the install script adds it.

**Run:**

```sh
curl --fail --location --proto '=https' --tlsv1.2 -o install.sh https://raw.githubusercontent.com/keystonelabs-hub/inbai/main/packaging/install.sh
less install.sh
sh install.sh --docker
inbai version
```

`less` shows the script to read. Press `q` to leave it. With Docker already installed, run `sh install.sh` without `--docker`.

**Expected:** `installed inbai and inbaid <version> in /usr/local/bin`, then a `Next:` line. `inbai version` prints one line with the release version.

**Check:** the `inbai version` line.

**If it fails:** if `docker` does not work after the script installed it, log out and in again. For anything else, ask for the error line and see [Install](install.md#install-script).

## 4. Set up the server

**Ask:** confirm the domain one last time. Tell them first: the end of the output shows a connect code once. Write it down somewhere safe, and do not paste it here.

**Run** on the server, as the user that will own the setup:

```sh
inbai init --public --domain agents.example.com
```

**Expected:** check lines, then several minutes of progress, maybe a `sudo` password prompt. It ends with `inbAI is installed for agents.example.com.`, a `Save now` part with the connect code, and DNS records.

**Check:** ask only two things. Does the output have the line `inbAI is installed for agents.example.com.`? Did they save the connect code? Step 6 shows the DNS records again, with no secret.

**If it fails:** ask for the last error line only.

- A port is in use: something already uses port 25, 80, or 443. Stop it and run `init` again, which is safe with the same domain. See [Troubleshooting](troubleshooting.md#init-says-port-25-80-or-443-is-in-use).
- A timeout with Stalwart and PostgreSQL logs: see [Init times out](troubleshooting.md#init-times-out).
- `config already records domain ...`: this user ran `init` for another domain. Use another user.
- No `Save now` part, or the code is lost: run `inbai connect-code rotate` after step 7.

## 5. Open the ports

**Ask:** whether the provider has a firewall panel.

The person opens inbound TCP ports 25, 80, and 443 in the provider's firewall, and in the server's firewall if it has one.

**Run** on their own computer:

```sh
nc -vz -w 5 mail.agents.example.com 25
```

**Expected:** a line that says the connection succeeded.

**Check:** it says succeeded.

**If it fails:** a timeout means port 25 is closed in a firewall, or the provider blocks it. Ask the provider.

## 6. Publish the mail DNS records

**Ask:** the whole output of the command below. It holds no secret.

**Run** on the server:

```sh
inbai domain add
```

**Expected:** a line that names the DNS zone, a `Required` and an `Optional` table with the columns `TYPE`, `HOST`, `PRIORITY`, `STATUS`, and `VALUE`, and a count of required records not published yet.

Guide the person through each row of the `Required` table:

- Only the `Required` rows must be published. The `Optional` rows help but are not needed.
- Type `HOST` as printed. It is the name without the zone that the header names, and `@` is the zone itself.
- For `MX`, the priority goes in its own field. Some panels keep MX in a separate mail section.
- Type each value as one line, without quotes. The RSA DKIM value is about 400 characters. Where the terminal wraps it, it is still one value.
- When the domain is a subdomain, no new or changed record may be at `@`.

**Check:** after 10 to 30 minutes, run the command again. Go on when it says `All required records are published.`

**If it fails:**

- `DKIM: not ready yet`: the keys are not made yet. Run the command again in a minute.
- `mismatch`: another value is at that name. A name may have only one `v=spf1` record, so change the existing one.
- The header names the wrong zone: see [Host and the DNS zone](domain-setup.md#host-and-the-dns-zone).

## 7. Check inbaid

**Ask:** the output of the first command.

**Run** on the server:

```sh
systemctl status inbaid
```

**Expected:** `Active: active (running)`. The person presses `q` to leave the screen.

**Run** on their own computer:

```sh
curl https://api.agents.example.com/healthz
```

**Expected:** `{"status":"ok"}`.

**Check:** both lines are as expected.

**If it fails:**

- `init` said under `Server` that `inbaid` is not a service: fix the reason, then run:

  ```sh
  inbai service install
  ```

- The service is `failed`: ask for the error lines from `journalctl -u inbaid -e`. See [Run inbaid as a service](install.md#run-inbaid-as-a-service).
- `curl` reports a certificate error: check that the API record from step 2 resolves and that ports 80 and 443 are open. Then read the log. `<config-dir>` is usually `~/.config/inbai`.

  ```sh
  docker compose -f "<config-dir>/stack/compose.yaml" logs caddy
  ```

## 8. Run the check

**Ask:** the output. It is safe.

**Run** on the server:

```sh
inbai doctor --wait 30m
```

**Expected:** one line per check, such as `DNS agents.example.com MX: ok`, then a `Registration` line. It checks again every 20 seconds and prints only lines that changed. When every check passes, it prints `All <n> checks pass.`

**Check:** no line has `fix:`. An optional DNS record that shows `optional, not published` does not fail, and the `Registration` line is for information and never fails. The number in `All <n> checks pass.` counts every line, the `Registration` line too.

**If it fails:** after 30 minutes it prints `Time ran out` and the open lines. Each `fix:` line says what to change. Fix it, then run the command again.

| Line | Go back to |
| --- | --- |
| `Address` | Step 2, the `mail.agents` record |
| `API address` | Step 2, the `api.agents` record |
| `DNS` | Step 6 |
| `PTR` | Step 2, reverse DNS |
| `Port 25` | Step 5 |
| `TLS` | Step 7, certificate error |
| `Blocklist`, listed | Ask that list for removal before sending mail |

Each kind of line is in [`inbai doctor`](troubleshooting.md#inbai-doctor).

## 9. Send and receive a first message

**Ask:** an email address at another provider that the person can read.

**Run** on the server:

```sh
inbai inbox create support
```

**Expected:** `Created support@agents.example.com`. The person sends a mail to that address from their other account, then runs:

```sh
inbai message list support@agents.example.com
```

**Expected:** a line with its subject and a preview. Then send one back:

```sh
inbai message send --from support@agents.example.com --to you@example.net --subject hello --body hello
```

**Expected:** `Sent hello to you@example.net`.

**Check:** the mail arrived in their other account.

**If it fails:** if `message list` prints `No messages.`, wait a minute and run it again. inbAI lists only the Inbox folder. Mail that the mail server files as spam goes to its Junk folder and is not listed. Send the test from a normal account at a large mail provider, not from a script or a server without SPF and DKIM.

If the mail you sent lands in spam or does not arrive, see [Deliverability](domain-setup.md#deliverability). A new server has no sending history.

## 10. Connect an agent

**Ask:** which app or agent they want to connect.

**Run:** nothing in the terminal. Choose one way:

- **An app that takes a URL** (experimental), such as Claude or ChatGPT: add a custom connector with the URL `https://api.agents.example.com/mcp`, and leave the client id and secret empty. The app opens a sign-in page on the server. The person enters the connect code there, never in a chat.
- **An agent that sends a key:** the person gives it the connect code and the address `https://api.agents.example.com`, in the agent's own setup. The agent key it gets is a secret too.

**Expected:** after the sign-in page, the app is connected.

**Check:** the sign-in page names the app they expect, such as `claude.ai`. Once their agents are connected, they run `inbai connect-code off` so nobody else can register.

**If it fails:** if the page shows the form again, the code was wrong. The details are in [Connect Claude or ChatGPT by URL](agents.md#connect-claude-or-chatgpt-by-url). That way has not been tested with the real apps yet.

## Done when

- `inbai doctor` ends with `All <n> checks pass.` and has no `fix:` line.
- One mail arrived in `support`, and one mail sent from it arrived.
- An agent is connected.

## Next steps

- [Run inbAI on a public host](public-host.md)
- [Agent credentials](agents.md#connect-code)
- [Backup](backup.md)
