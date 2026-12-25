Status: current — the Docker-mode steps were run on a local install made by `inbai init`. The `systemctl` commands, a rerun with `--public`, and the external-mode lines were not run.

# Replace a leaked secret

This page shows how to replace each inbAI secret when it leaked, and how to check that the old value no longer works. It is for the operator of a server set up with `inbai init`.

| Secret | Where it lives | What it opens | Steps |
| --- | --- | --- | --- |
| Operator token | `operatorToken` in `config.json`, or `INBAI_OPERATOR_TOKEN` | Every operator route: all agents and inboxes | [Operator token](#operator-token) |
| Operator password | `operatorPassword` in `config.json` | The mail login `operator@<domain>` | [Operator password](#operator-password) |
| Recovery password | Nowhere on disk in Docker mode | Nothing once `init` has finished | [Recovery password](#recovery-password) |
| Database password | `PG_PASSWORD` in the stack's `.env`, and `databaseUrl` in `config.json` | The `inbai` and `stalwart` databases | [Database password](#database-password) |
| Stalwart API key | `apiKey` in `config.json` | Every inbox on the mail server | [Stalwart API key](#stalwart-api-key) |
| Client secret | The agent's client, as `INBAI_CLIENT_SECRET` | That agent's grants | [Client secret](#client-secret) |
| Agent key | The agent's client | That agent's grants | [Agent key](#agent-key) |

When `config.json`, the stack's `.env`, a backup folder, or the whole server leaked, follow [If everything leaked](#if-everything-leaked).

## Before you start

Run the steps on the server, as the user that ran `inbai init`. Set three shell variables first:

```sh
CONFIG_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/inbai"
API='<apiUrl from config.json>'
STALWART='<stalwartUrl from config.json>'
```

On macOS, set `CONFIG_DIR="$HOME/Library/Application Support/inbai"` instead. `API` and `STALWART` are the `apiUrl` and `stalwartUrl` values in `config.json`: addresses, not secrets.

Each check uses the old value. Take it from the leaked copy or from a backup, and type it only into the command on the server.

> [!WARNING]
> Never paste a secret into a chat, an issue, or a log. If an assistant helps you, run the commands yourself and share only the status codes.

## Operator token

### What stops working

Every machine and script that holds the old token gets `401` until it has the new one. `inbaid` restarts once, so API calls fail for the seconds it takes to start.

### Steps

1. Make a new token:

   ```sh
   openssl rand -hex 32
   ```

2. Open `config.json` in an editor and put the new token in `operatorToken`. Keep the quotes:

   ```json
   "operatorToken": "<new token>",
   ```

   Always change the file, also when you start `inbaid` with `INBAI_OPERATOR_TOKEN`. That variable comes before the file, so set it to the new token too, wherever it is set. If the file keeps the old token, the old token works again as soon as the variable is unset.
3. Restart `inbaid`. The old token works until this restart.

   ```sh
   sudo systemctl restart inbaid
   ```

   If you run `inbaid serve` in a terminal, stop it with Ctrl-C and start it again.
4. On every other machine that ran `inbai login`, log in with the new token, as in [login](cli.md#login):

   ```sh
   export INBAI_OPERATOR_TOKEN='<new token>'
   inbai login --url https://api.agents.example.com
   ```

   Change it too in every script and service that sets `INBAI_OPERATOR_TOKEN`.

### Check

```sh
curl -s -o /dev/null -w '%{http_code}\n' -H 'Authorization: Bearer <old token>' "$API/v1/agents"
unset INBAI_OPERATOR_TOKEN
inbai agent list
```

Expected: `401` for the old token, then your agents. `inbai` reads `INBAI_OPERATOR_TOKEN` before `config.json`, so `unset` makes this check read the new token from the file.

## Operator password

### What stops working

`init` restarts Stalwart, so mail delivery and API calls that reach Stalwart pause for a short time. A script that exports `INBAI_OPERATOR_PASSWORD` for `inbai domain relay` needs the new value.

### Steps

1. Open `config.json` in an editor and set `operatorPassword` to an empty string:

   ```json
   "operatorPassword": ""
   ```

2. Run `inbai init` again with the same domain and the same flags as the first time:

   ```sh
   inbai init --domain agents.example.com
   ```

   On a public install, add `--public`. `init` makes a new password, sets it on `operator@<domain>`, and saves it in `config.json`. It keeps the connect code and does not show it again.

### Check

```sh
curl -sk -o /dev/null -w '%{http_code}\n' -u 'operator@agents.example.com:<old password>' "$STALWART/jmap/session"
```

Expected: `401`. Use this command only with the old password: `curl -k` does not check which server answers.

## Recovery password

### What stops working

Nothing. In Docker mode there is nothing to replace.

`init` makes a new random recovery password on every run and uses it only while Stalwart is in recovery mode. It writes the password to no file, and it restarts Stalwart with no recovery administrator. An old value opens nothing.

### Steps

None. If `init` was interrupted, run it again, as in [Init was interrupted](troubleshooting.md#init-was-interrupted), so Stalwart leaves recovery mode.

### Check

```sh
cd "$CONFIG_DIR/stack"
docker compose exec -T stalwart sh -c 'test -z "$STALWART_RECOVERY_ADMIN" && echo empty || echo set'
```

Expected: `empty`. Stalwart runs with no recovery administrator. The check never prints the value. If it prints `set`, run `init` again as above.

## Database password

The password belongs to the PostgreSQL role `stalwart`, which owns the `inbai` and `stalwart` databases. It is `PG_PASSWORD` in the stack's `.env`, and it is part of `databaseUrl` in `config.json`.

### What stops working

From step 2 on, a new database connection with the old password is refused. Step 4 recreates PostgreSQL and Stalwart, and from then until `inbaid` restarts in step 5, calls that need the database fail with `internal error`. A shell that exports `INBAI_DATABASE_URL` needs the new address.

### Steps

1. Go to the stack folder and make a new password:

   ```sh
   cd "$CONFIG_DIR/stack"
   PG_NEW="$(openssl rand -hex 24)"
   ```

2. Set it on the role. Do this before you change `.env`: PostgreSQL reads `PG_PASSWORD` only when its volume is first created.

   ```sh
   echo "ALTER ROLE stalwart PASSWORD '$PG_NEW';" | docker compose exec -T postgres psql -U stalwart -d stalwart -v ON_ERROR_STOP=1
   ```

   Expected: `ALTER ROLE`.
3. Put the new password in `.env`:

   ```sh
   sed "s/^PG_PASSWORD=.*/PG_PASSWORD=$PG_NEW/" .env > .env.new && mv .env.new .env && chmod 600 .env
   ```

4. Run `inbai init` again with the same domain and the same flags as the first time:

   ```sh
   inbai init --domain agents.example.com
   ```

   On a public install, add `--public`. `init` writes the new password into `databaseUrl` and starts PostgreSQL and Stalwart with it.
5. Restart `inbaid`:

   ```sh
   sudo systemctl restart inbaid
   ```

   Or stop `inbaid serve` with Ctrl-C and start it again.

> [!CAUTION]
> If `init` stops with `password authentication failed`, the role still has another password than `.env`. Run step 2 again in the same shell, then step 4. Do not run the `down -v` command that `init` prints: it deletes all mail, inboxes, and accounts.

### Check

In the same shell:

```sh
docker compose exec -T -e PGPASSWORD='<old password>' postgres psql -h postgres -U stalwart -d inbai -c 'SELECT 1' </dev/null
docker compose exec -T -e PGPASSWORD="$PG_NEW" postgres psql -h postgres -U stalwart -d inbai -c 'SELECT 1' </dev/null
unset PG_NEW
```

Expected: `password authentication failed for user "stalwart"` for the old password, and one row with `1` for the new one. Then send a test message with `inbai message send`.

## Stalwart API key

### What stops working

`init` restarts Stalwart. From the moment `init` removes the old key until `inbaid` restarts, calls that reach the mail server fail with `internal error`.

### Steps

1. Open `config.json` in an editor and set `apiKey` to an empty string:

   ```json
   "apiKey": "",
   ```

2. Run `inbai init` again with the same domain and the same flags as the first time:

   ```sh
   inbai init --domain agents.example.com
   ```

   On a public install, add `--public`. `init` issues a new key, saves it in `config.json`, and removes the service account's other keys from Stalwart.
3. Restart `inbaid`:

   ```sh
   sudo systemctl restart inbaid
   ```

   Or stop `inbaid serve` with Ctrl-C and start it again.

### Check

```sh
curl -sk -o /dev/null -w '%{http_code}\n' -H 'Authorization: Bearer <old key>' "$STALWART/jmap/session"
```

Expected: `401`. Use this command only with the old key: `curl -k` does not check which server answers. For the new key, run `inbai doctor`:

```sh
inbai doctor
```

Expected: lines that begin with `DNS`. `doctor` reads those records from Stalwart with the new key. When Stalwart refuses the key, `doctor` prints only an error with `HTTP 401`. On a local install, `fix` lines are normal. `inbai message send` works again too.

## Client secret

### What stops working

Nothing for other agents. The agent stops at step 3 if it still uses the old secret, so give it the new one first.

### Steps

Follow [Replace a client secret](agents.md#replace-a-client-secret). In short:

1. Run `inbai agent create ada` again. Expected: a new `id` and `secret` for the same agent, with the same grants.
2. Give the new id and secret to the agent, and check that it works with them.
3. Revoke the old client id:

   ```sh
   inbai agent credential revoke OLD_CLIENT_ID
   ```

   Expected: `Revoked client credential OLD_CLIENT_ID`. `DELETE /v1/credentials/OLD_CLIENT_ID` does the same and answers `204`.

### Check

```sh
curl -s -o /dev/null -w '%{http_code}\n' -X POST -d grant_type=client_credentials \
  -d 'client_id=OLD_CLIENT_ID' -d 'client_secret=<old secret>' "$API/oauth/token"
```

Expected: `401`. An access token from the old credential is `401` on its next request too.

## Agent key

### What stops working

Nothing for other agents. The client that holds the key stops at step 3 if it still uses the old key.

### Steps

1. Make a new key for the agent, as in [Agent keys](agents.md#agent-keys):

   ```sh
   inbai agent key create --label 'hosted client' ada
   ```

2. Put the new key in the client's settings.
3. Revoke the old key. `inbai agent key list ada` shows its id.

   ```sh
   inbai agent key revoke KEY_ID
   ```

   Expected: `Revoked key KEY_ID`.

### Check

```sh
curl -s -o /dev/null -w '%{http_code}\n' -H 'Authorization: Bearer <old key>' "$API/v1/me"
```

Expected: `401`.

## Other secrets

- **Connect code:** run `inbai connect-code rotate`. See [Rotate, switch off, and check](agents.md#rotate-switch-off-and-check).
- **Reconnect code:** make a new one for the same agent, or let it expire. See [Rules for a reconnect code](agents.md#rules-for-a-reconnect-code).
- **Sign-in connection:** run `inbai connection revoke`. See [List and revoke connections](agents.md#list-and-revoke-connections).
- **Relay password:** change it with your relay provider, then run `inbai domain relay` again. See [domain relay](cli.md#domain-relay).
- **Mail server certificate:** Stalwart holds the private key of the certificate that `inbaid` knows it by, so a copy of the `stalwart` database, as in a full backup, holds it too. In `config.json`, set `stalwartCertSha256` to `""`. Run `inbai init` again with the same domain and the same flags, then restart `inbaid`. `init` puts a new certificate in the place of the old one and saves its value. From the moment `init` does so until `inbaid` restarts, calls that reach the mail server fail with `internal error`.
- **Signing key:** do the four steps in step 5 of [If everything leaked](#if-everything-leaked), also when nothing else leaked. Every access token issued before stops working.
- **Webhook secret:** delete the webhook with `DELETE /v1/webhooks/{id}` and create it again. The new create returns a new secret. See [Webhooks](../agents/events.md#webhooks).

## If everything leaked

A leaked `config.json` or stack `.env` holds the operator token, the operator password, the Stalwart API key, and the database password. A backup folder holds them too, and its `inbai.json` holds the signing key and webhook secrets. A copy of the `stalwart` database, as in a full backup, also holds the private key of the [mail server certificate](#other-secrets).

Replace them in this order. One `init` run replaces the API key, the operator password, and the database password together.

1. Replace the [operator token](#operator-token), steps 1 to 3. Do this first: on a public host it works from the internet.
2. Do steps 1 to 3 of the [database password](#database-password): a new password, `ALTER ROLE`, and `.env`.
3. In `config.json`, set `apiKey` and `operatorPassword` to `""`. If a backup of the `stalwart` database, the database itself, or the whole server leaked, or someone had a shell on the server, set `stalwartCertSha256` to `""` too.
4. Run `inbai init` again with the same domain and the same flags.
5. If a backup, the `inbai` database, the whole server, or the signing key itself leaked, or someone had a shell on the server, replace the signing key in this order:
   1. Stop every `inbaid` process.
   2. Run `DELETE FROM signing_key;` in the `inbai` database, as in [Secret too short on startup](troubleshooting.md#secret-too-short-on-startup).
   3. If you set `INBAI_SIGNING_KEY`, set it to a new value of at least 32 bytes, such as the output of `openssl rand -hex 32`, on every `inbaid` process. `inbaid` stores that value as the new key, so the old value would come back.
   4. Start `inbaid` again.

   In any other case, leave the signing key and `INBAI_SIGNING_KEY` as they are, and restart `inbaid`.
6. If a backup, the `inbai` database, or the whole server leaked, or someone had a shell on the server, delete each webhook and create it again, as in [Other secrets](#other-secrets). The old secrets keep signing until then.
7. Do step 4 of the [operator token](#operator-token) on every other machine.
8. Run the check of each section.

If someone had a shell on the server, or the whole server leaked, also rotate the connect code and replace the client secrets and keys of agents whose settings were on that server.

## External mode

With `inbai init --url` or the [deploy/compose](../../deploy/compose/README.md) stack, inbAI does not own every value. What differs:

- **Operator token:** the same steps. It is an inbAI value in both modes; restart `inbaid` wherever it runs.
- **Operator password:** `init` never changes an existing operator account. Change the password of `operator@<domain>` in your Stalwart, then use it as `INBAI_OPERATOR_PASSWORD`.
- **Recovery password:** it is your Stalwart's recovery administrator password, such as `STALWART_RECOVERY_ADMIN_PASSWORD` in deploy/compose. Change it where your Stalwart sets it.
- **Database password:** change it in your database, then in `databaseUrl` or `INBAI_DATABASE_URL`, and wherever Stalwart reads it, such as `PG_PASSWORD` in deploy/compose. Restart both.
- **Stalwart API key:** set `apiKey` to `""` and run `inbai init --url` with `INBAI_RECOVERY_PASSWORD` while your Stalwart accepts its recovery administrator. It issues a new key and removes the service account's other keys. Restart `inbaid`.
- **Mail server certificate:** set `stalwartCertSha256` to `""` and run `inbai init --url` in the same way. Stalwart uses the new certificate from its next start. Restart `inbaid` after that.
- **Client secret and agent key:** the same steps.

## Next steps

- [Backup](backup.md): what a backup holds, and how to keep it safe.
- [Agent credentials](agents.md): client credentials, keys, and the connect code.
- [What public mode puts on the internet](public-host.md#what-public-mode-puts-on-the-internet)
- [Troubleshooting](troubleshooting.md)
