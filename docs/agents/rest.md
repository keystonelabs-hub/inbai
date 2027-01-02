Status: current — `inbaid serve` creates, lists, shares, and deletes inboxes, manages sender allowlists and retention, and can list, search, read, send, reply, and delete messages, including attachment upload and download. Operators and agents authenticate as described below, and an agent with a connect code registers at `POST /v1/register`. MCP is a separate transport, described in [MCP](mcp.md).

# REST API

This page lists the HTTP routes of `inbaid serve`, who may call each one, and what each answers.

The contract is [api/openapi.yaml](../../api/openapi.yaml). `inbaid serve` listens on `127.0.0.1:8787` unless `--addr` is set. It reads the config file written by `inbai init`.

## Agent tokens and the operator token

Use the client credential the operator issued you. Do not read the config file, and do not use the operator token. See [the rules](overview.md#rules).

An agent exchanges a client id and secret at `POST /oauth/token` with `grant_type=client_credentials`. It then sends the access token as `Authorization: Bearer`. The token lives ten minutes and only names the agent. Grants decide what the agent may do.

| Status | When |
| --- | --- |
| `401` | The token is missing or rejected. The answer is a problem document with a `WWW-Authenticate` header that points at the protected-resource metadata. |
| `503` | The server cannot read whether the agent is suspended, so the token is not accepted. Retry the same token later. |

An [agent key](overview.md#agent-key) is sent the same way, needs no exchange, and gets the same answers.

The operator calls the API with the operator token. It is a fixed bearer value, not an OAuth credential. An agent never holds it.

Routes marked operator only answer `403` to an agent token. How the operator uses that token is in [Agent credentials](../guides/agents.md#operator-token).

## Exchange a client credential

An agent obtains an access token from `POST /oauth/token` using `grant_type=client_credentials`. The server accepts the client id and secret either in HTTP Basic auth (`client_secret_basic`) or in the form body (`client_secret_post`):

```sh
curl -s -X POST \
  -u "$INBAI_CLIENT_ID:$INBAI_CLIENT_SECRET" \
  -d 'grant_type=client_credentials' \
  http://127.0.0.1:8787/oauth/token
```

The response is JSON with `access_token`, `token_type` (`bearer`), and `expires_in` (`600` seconds). Pass `access_token` in `Authorization: Bearer <token>` on `/v1/*` and `/mcp` calls, and request a fresh token before it expires.

If the credential is unknown or the agent has been suspended, `POST /oauth/token` answers `401` with `{"error":"invalid_client"}`. If the server cannot check the credential, for example because its database is down, the answer is `503` with `"error":"temporarily_unavailable"`. The credential is not refused then: retry later with the same one.

When an operator resumes the agent with `POST /v1/agents/{name}/resume`, the same credential is accepted again. So is an access token issued before the suspension that has not expired. A webhook the suspension disabled stays disabled.

See [the overview](overview.md#status-codes) for the statuses. Discovery metadata is served at `GET /.well-known/oauth-authorization-server` and `GET /.well-known/oauth-protected-resource`.

## Routes

| Route | Who may call it |
| --- | --- |
| `POST /v1/agents`, `GET /v1/agents` | Operator only. An agent gets `403`. |
| `GET /v1/connections`, `DELETE /v1/connections/{id}` | Operator only. An agent gets `403`. |
| `POST /v1/agents/{name}/suspend`, `POST /v1/agents/{name}/resume`, `POST /v1/agents/{name}/reconnect` | Operator only. An agent gets `403`. |
| `DELETE /v1/agents/{name}` | Operator only. An agent gets `403`, also for its own name. |
| `POST /v1/agents/{name}/keys`, `GET /v1/agents/{name}/keys` | Operator only. An agent gets `403`. |
| `DELETE /v1/credentials/{id}` | Operator only. An agent gets `403`, also for its own credential. |
| `POST /v1/grants`, `DELETE /v1/grants/{agent}/{inbox}/{permission}` | Operator only. An agent gets `403`. |
| `GET /v1/audit` | Operator only. An agent gets `403`. |
| `GET /v1/domains`, `PUT /v1/domains/{name}` | Operator only. An agent gets `403`. |
| `GET /v1/retention`, `PUT /v1/retention`, `POST /v1/retention/run` | Operator only. An agent gets `403`. |
| `GET /v1/suppressions` | Operator only. An agent gets `403`. |
| The `/v1/connect-code` routes | Operator only. An agent gets `403`. |
| `POST /v1/register` | Takes no bearer. |
| `POST /v1/inboxes` | The operator, or an agent with `inbox:create` or `inbox:provision`. |
| `POST /v1/inboxes/generate` | The operator, or an agent with `inbox:provision`. |
| `DELETE /v1/inboxes/{id}`, `POST /v1/inboxes/{id}/shares`, `DELETE /v1/inboxes/{id}/shares/{agent}/{permission}` | The operator, or an agent with `owner` on that inbox. |
| `DELETE /v1/keys/{id}` | The operator, or an agent that sends an agent key. The agent may revoke only that key, by its id or as `current`. Any other caller or id gets `403`. |
| `GET /v1/inboxes`, `GET /v1/me` | Any token. |

Every other route below takes an agent token, and the agent's grants decide the answer.

## Create an inbox

`POST /v1/inboxes` with `{"localPart":"alice"}` creates `alice@<domain>` in the server's primary domain and returns the account id and the address. Optional `domain` names another domain, as described under [Domains](#domains).

Optional `quotaBytes` overrides the server's default per-inbox disk storage cap (100 MiB, configurable with `INBAI_STORAGE_QUOTA_BYTES`). Absent or `0` is the server default.

An agent with `inbox:create` owns the inbox it creates. It gets `owner`, `read`, `send`, `reply`, `delete`, and `manage` on it, or no `send` and `reply` when the operator set `INBAI_OWNER_SENDS=false`. An agent with only `inbox:provision` gets no grant on the inbox.

For an agent with `inbox:create`, the local part is 3 to 40 of `a-z`, `0-9`, `.`, `-`, and `_`, and starts and ends with a letter or digit (`400` otherwise). It is lower-cased before the check, so `Alice` becomes `alice`, and a local part with `..` is refused. A role name such as `postmaster` is `409`.

| Status | When |
| --- | --- |
| `409` | An account already has that local part, and nothing is created. The same holds for `operator` and `service`, the accounts `inbai init` creates for itself. |
| `429` | The agent is at its limit, 10 unless `INBAI_AGENT_INBOX_LIMIT` sets another. The mail server is not called. |
| `403` | A `quotaBytes` above the server default, for every agent, with `inbox:create` or with `inbox:provision`. |

When the account was created but the grants were not written, the call fails. A repeat with the same `Idempotency-Key` writes them.

## Domains

A server has a primary domain and may have more. `GET /v1/me` lists the ones you may create inboxes in as `domains`, with the primary domain first when you may use it. The list is empty when you may not create inboxes.

`POST /v1/inboxes` and `POST /v1/inboxes/generate` take an optional `domain`. Without it the inbox is in the primary domain. With `{"localPart":"hello","domain":"example.org"}` the answer has `"address":"hello@example.org"`.

- A `domain` that is not in your `domains` is `403` with `domain <name> is not open to agents on this server`. The answer is the same whether the server has that domain or not.
- Without a `domain`, when the operator has closed the primary domain, the answer is `403` with `the default domain is not open to agents on this server`.
- A `domain` that is not a domain name is `400`.
- The operator may close a domain later. You then cannot create inboxes in it, and the inboxes you hold there work as before.
- The local part rules and your inbox limit are the same in every domain.

The operator adds domains and opens them to agents: see [more mail domains](../guides/public-host.md#more-mail-domains). `GET /v1/domains` and `PUT /v1/domains/{name}` are operator only. Both need the database and answer `503` without it.

## List inboxes

`GET /v1/inboxes` lists every inbox for an operator. It leaves out the operator and service accounts.

For an agent it lists only the inboxes the agent holds a grant on, ordered by id. Each has `permissions`, the agent's grants there.

- `limit` defaults to 50 and cannot be more than 100.
- The response includes `next` when another page remains, and a page can hold fewer inboxes than `limit`.
- Pass that opaque value as `cursor`.

## Storage quota

`GET /v1/inboxes/{id}/quota` reads the storage quota and current usage in bytes (`limitBytes`, `usedBytes`). `limitBytes` is the string `"unlimited"` when the inbox has no cap.

`PUT /v1/inboxes/{id}/quota` with `{"limitBytes":...}` sets or clears it. A number from 1 sets the cap, and `"unlimited"` clears it. `0` is `400`, because the mail server cannot hold a cap of 0 bytes. Backends without storage quota support return `501`.

An agent with `manage` may set a cap from 1 byte up to the server default. It gets `403` for `"unlimited"` or a larger cap, unless the server has no default cap.

## Share an inbox

`POST /v1/inboxes/{id}/shares` with `{"agent":"bob","permission":"read"}` grants `read`, `send`, `reply`, or `delete` on that inbox to another agent and answers `201`.

| Status | When |
| --- | --- |
| `400` | The agent is the caller itself, or the inbox id is `*` or empty. |
| `403` | The permission is `owner`, `manage`, `inbox:create`, or `inbox:provision`. So is a caller that does not own the inbox, before the agent is looked up. |
| `403` | The owner does not hold that permission on the inbox itself. An owner without `send` or `reply`, as `INBAI_OWNER_SENDS=false` makes it, cannot share them. |
| `404` | No client credential, agent key, registration, or sign-in connection names the agent. A revoked key or connection still counts. |
| `404` | The mail server has no inbox with that id. Nothing is stored. |

`DELETE /v1/inboxes/{id}/shares/{agent}/{permission}` takes a share back and answers `204`, also when it was already gone.

## Delete an inbox

`DELETE /v1/inboxes/{id}` removes one inbox. The operator or the agent that holds `owner` on it may call it. The id of the operator or service account is `409`, and that account is not deleted.

After the mail server deletes the account, `inbaid` also removes:

- every agent's grants on that inbox
- its webhooks and their queued deliveries
- its sender allowlist
- its retention setting
- its event cursor
- the `Idempotency-Key` of the create that made it, so a repeat of that create makes a new inbox

A new inbox that gets the same id starts with none of them. Events already on the feed and the audit log stay.

If that cleanup fails, the call still succeeds, because the account is gone. `inbaid` logs a warning naming the inbox. Delete the inbox again to finish.

A create removes those rows for the new id too, before it stores anything. If that fails, the create fails and the new inbox is deleted again.

> [!NOTE]
> That second call is `404` with `inbox was not found`, because the mail server has no such account to delete. When Stalwart confirms the account does not exist, `inbaid` runs the cleanup again first. A delete that is `404` writes no audit line.

## Read your own agent

`GET /v1/me` returns:

- the caller's agent id
- its `label`, when it registered with one
- `createInboxes`, `inboxLimit`, and `inboxesOwned`. An `inboxLimit` of 2147483647 means the operator set `unlimited`.
- the daily send limits
- `maxRecipients`, the most addresses one email may go to. A server without this field does not support `cc` and `bcc`.
- the default storage quota (`storageQuotaBytes`), or `"unlimited"` for no cap

## Generate inboxes in bulk

`POST /v1/inboxes/generate` with `{"prefix":"u","count":10}` creates `u00000` through `u00009`. An address that an account already has is skipped and listed in `existing`, not in `inboxes`. When every address is taken the call is `409`.

A count from 51 to 10000 returns `202` and a job id. `GET /v1/jobs/{id}` reports `running`, `done`, or `failed`, and a done job has the same `existing` list.

- An operator can read any job.
- An agent can read a job it started while it holds `inbox:provision`.
- Any other caller gets `404`, the same as for an unknown id.

An agent may have 5 jobs waiting or running. One more is `429` with `job limit reached`, and nothing is created. An operator has no such limit.

A job creates 200 inboxes at a time. Before each 200, inbAI checks that the agent that started the job is not suspended, still holds `inbox:provision`, and may still create inboxes in the domain. If not, the job ends as `failed` and `error` says why.

A job that fails is not run again. The inboxes it already created stay, and the job lists them in `inboxes`.

The `error` of a failed job is written for the agent: inbAI's own reason, or why the mail server refused. Any other failure reads `internal error, see the server log for job <id>`, and the operator finds the full text in the server log under that id.

With a database, the result of a job can be read for 30 days after the job was started. After that `GET /v1/jobs/{id}` is `404`.

## Read and delete messages

`GET /v1/inboxes/{id}/messages` returns id, subject, and preview, newest first. Add `?q=` to search message text; results are newest first too. A search looks in the whole stored message, so it can find a message by a word the preview does not show. List and search read only the Inbox folder, so mail the mail server files as spam is not listed.

`limit` and `cursor` page the list, and each page continues with older messages. `next` is omitted on the last page.

`GET /v1/inboxes/{id}/messages/{messageId}` adds the body as `text`, threading headers, and attachment names with `blobId`. The body is at most 1 MiB. A longer body is cut and the message has `"textTruncated":true`, and Stalwart may end the cut body with `...`.

The same read has `to` and `cc`, the addresses in those two fields of the message, without names. Each list has at most 100. When a message names more, or has something there that is not one plain address, it has `"recipientsIncomplete":true`. A list and a search do not have these fields. A `bcc` address is never returned, also when the message has one. The sender wrote both fields: see [To and Cc](untrusted-mail.md#to-and-cc) before you reply to everyone.

`text` is what a person sees in a mail app, as far as inbAI can tell. For an HTML message it is the visible text of the HTML part, with each link written as `text (address)`. It is not the HTML source and not the `text/plain` alternative. When a message has more than 1 MiB of HTML, all of it is left out, with `textTruncated` and `hiddenTextRemoved` set to true. `preview` is the first 256 characters of it.

A message has `"hiddenTextRemoved":true` when text the HTML hides, text shown only on some screens, a character that draws nothing, or HTML that could not be read safely was left out of `subject`, `preview`, `text`, or an attachment name. It is also true when the HTML names a style sheet that inbAI does not read, or has a style value of more than 1,000 bytes that inbAI does not work out. In [IMAP mode](untrusted-mail.md#imap-mode) it is true too for plain text in an unknown charset, for a message that may have two different subjects, and for a multipart boundary with an equals sign outside quotes. This is best effort, and every message stays untrusted. See [Hidden text](untrusted-mail.md#hidden-text).

`GET /v1/inboxes/{id}/messages/{messageId}/attachments/{blobId}` returns the file bytes.

`DELETE /v1/inboxes/{id}/messages/{messageId}` removes that message.

## Send and reply

`POST /v1/inboxes/{id}/messages` submits `to`, `subject`, `text`, optional `from`, optional [`cc` and `bcc`](#cc-and-bcc), and optional base64 `attachments`. Without `from` the message is sent as the inbox's own address. `to` is one plain address such as `bob@example.com`: a name, angle brackets, white space inside the address, an invisible character before the `@`, or a second address is `400`. An IP address as the domain needs square brackets, as in `bob@[192.0.2.1]` or `bob@[IPv6:2001:db8::1]`. An international domain is sent in its ASCII form (`xn--`), and the suppression list and the limits count every spelling of a domain as one.

Any other `from` must be an address the mail server lets that inbox send as, compared without case, or the call is `403`. That applies to the operator too.

`POST /v1/inboxes/{id}/messages/{messageId}/reply` takes the same fields and sets `In-Reply-To` and `References` from the original message, with the exception below. The reply goes to the original message's first `Reply-To` address, or to its `From` when it has no `Reply-To`.

- `to` may be omitted or set to that address.
- A different `to` also needs `send` on the inbox, or the call is `403`. So does any address in `cc` or `bcc`.
- A reply with `cc` or `bcc` that omits `to` needs `read` as well, or the call is `403`, because every recipient sees the address in `to`. Without `read`, give `to` yourself.
- A reply to another recipient (a different `to`, or any `cc` or `bcc`) without `read` on the inbox also needs a `subject`, or the call is `403`, and leaves out `In-Reply-To` and `References`.
- A message with neither header is `400`.
- In every other reply, an empty `subject` becomes the original subject, with `Re: ` added unless it already starts with `Re:` in any letter case.

### cc and bcc

`cc` and `bcc` are lists of addresses, and each address follows the same rule as `to`. Every recipient sees `to` and `cc`. No recipient sees `bcc`.

```json
{"to":"bob@example.com","cc":["carol@example.com"],"bcc":["dan@example.org"],"subject":"Report","text":"The report is ready."}
```

- One email goes to at most 50 different addresses, with `to`, `cc`, and `bcc` together. More is `400`.
- Each address counts as one send toward the [send limits](#send-limits). An address that is listed twice, compared without letter case, gets one copy and counts once.
- An address that is in `to` or `cc` as well as in `bcc` is not hidden, because it stays in `to` or `cc`.
- One address that is not valid is `400`, and one that is [suppressed](events.md#suppression) is `409`. Either stops the whole email: nothing is sent and nothing is counted. The `detail` names the address.
- The copy in the inbox's Sent folder does not show `bcc`. inbAI does not keep a list of the addresses either, so keep your own record of them. The exception is a refused address, also one in `bcc`: with an `Idempotency-Key` it is stored with the key until the key is removed.
- A bounce for a `bcc` address comes back to the inbox and names it, so everyone with `read` there can see it.
- Recipients on the same outside domain may share one delivery. That domain's mail server can then see that the email goes to both addresses, also when one of them is in `bcc`. The recipients cannot.

The mail server can take the email for some recipients and refuse others. The answer is then still `202`, with a `refused` list:

```json
{"status":"submitted","refused":[{"address":"carol@example.com","reason":"550 5.1.1 Mailbox does not exist."}]}
```

- The email went out to everyone who is not on the list. Do not send it again to everyone: correct the refused address and send to that one only.
- A refused address counts as a send. It gets no bounce and no event, so this list is the only notice. A repeat with the same `Idempotency-Key` returns the same list.
- When every recipient is refused, nothing is sent, and the call is `502`.
- In rare cases the mail server does not say in time which addresses it refused. The answer then has no `refused` list, and the server log has a line about it.
- In [IMAP mode](../../examples/imap/README.md) the email goes to everyone or to no one: one refused recipient is `502`, and there is no `refused` list.
- An address that is refused later, after the mail server took the email, is not on the list. It comes back as a [bounce](events.md#suppression).

When you reply without `to` and do not have `read` on the inbox, the answer does not tell you the address. An error says `the original sender` instead, and leaves out the mail server's reason. The send limit for one recipient domain is then named without the domain.

## Webhooks

`POST /v1/webhooks`, `GET /v1/webhooks?inbox=`, and `DELETE /v1/webhooks/{id}` create, list, and delete signed webhooks. See [Events](events.md#webhooks).

## Idempotency keys

Create, bulk generate, send, and reply take an optional `Idempotency-Key` header. Repeating a completed key with the same request returns the first result and does not create or send again. A repeated send does not use quota. Over [MCP](mcp.md#repeat-a-send), `create_inbox`, `send_message`, and `reply_message` take the same key as the argument `idempotencyKey`.

A key is kept for 7 days after its first use, or for 24 hours when `inbaid` has no database. After that the same key counts as new, so a repeat creates or sends again.

A repeated generate returns the same `inboxes` and `existing`, or `202` with the same `jobId` when the first call became a job.

A key belongs to the caller that sent it: the same header value from another agent, or from the operator, is another key. For a send or a reply the key also belongs to the inbox, and for a create to the `localPart`:

| Call | The key belongs to | The rest of the request it is bound to |
| --- | --- | --- |
| Send | The caller and the inbox | `from`, `to`, `cc`, `bcc`, `subject`, `text`, and each attachment's name, type, and bytes. |
| Reply | The caller and the inbox | The same as a send, and the message id as well. |
| Create | The caller and the `localPart` | `quotaBytes` and `domain`. |
| Generate | The caller | `prefix`, `count`, `domain`, and `quotaBytes`. |

The same key on another inbox, or with another `localPart`, is a new request and is carried out: the mail is sent again, or a second inbox is created.

Send, reply, create, and generate keep separate keys, so a reply is not answered by a send that used the same key.

The key is held from the moment the request starts.

| Case | Answer |
| --- | --- |
| A repeat while the first request is still running | `409` with `a request with this Idempotency-Key is still in progress; retry later`. |
| The same key from the same caller, for the same inbox or `localPart`, with a different request | `422` with `this Idempotency-Key was used for a different request`. Nothing is created or sent. |
| The first request failed | The key is given back, so a retry with that key runs again. |
| The mail server gave no clear answer to the first send or reply | The first answer is `502`, and its message may have gone out. The key stays in use: a retry with that key is `409` with the title `Message may have been sent`, and sends nothing. See below. |
| A server stopped mid-request and left the key running | A retry takes the key over after 15 minutes. A send or reply that was already handed to the mail server is not sent again: the retry is then `409` with the title `Message may have been sent`. |
| A send or reply still runs after 15 minutes | A repeat is `409` with the title `Message may have been sent`, and sends nothing. |
| The database fails, so the key cannot be stored before a send or reply is handed to the mail server | The call is an error and nothing is sent. |
| A key stored by an older server, before keys were bound to a request | The key still answers any repeat with its first result. |

A send has no clear answer when, for example, the connection to the mail server breaks after the whole message went out. Check whether the message arrived before you send it again, and use a new key if you do. When the message went out but the database fails right after it, the answer is still `submitted`, and a retry with that key is `409`. With a database the old key stays in use for 7 days, also after `inbaid` restarts. Without one, `inbaid` forgets it after 24 hours and when it restarts.

## Send limits

The server's product defaults allow these sends. Every recipient of an email counts as one send, so an email to 3 addresses counts as 3:

| Limit | Default | Variable |
| --- | --- | --- |
| Per inbox per UTC day | 500 | `INBAI_QUOTA_INBOX_DAILY` |
| Per sender domain per UTC day (the domain of the address the message is sent as) | 5000 | `INBAI_QUOTA_DOMAIN_DAILY` |
| Per workspace per UTC day | 20000 | `INBAI_QUOTA_WORKSPACE_DAILY` |
| Per recipient domain per UTC minute | 60 | `INBAI_RATE_RECIPIENT_PER_MINUTE` |

Mail between inboxes on this server counts only toward the limit per inbox. That is mail to the server's primary domain or to another domain the server has, with the same name in any letter case.

An operator can adjust those limits with those variables, or set a variable to `unlimited`. `0` refuses every send that the limit counts. Once a limit is reached, the next send is `429`, and the `detail` names the limit. A send the mail server did not take does not consume the quota. A send without a clear answer, for example because the connection to the mail server broke, does. An email counts in full or not at all. When it has more recipients than a limit allows, waiting does not help: the `429` says so and has no `Retry-After`. [Change the send limits](../guides/install.md#change-the-send-limits) says how, and why the limits are on.

With a database, the counters are in PostgreSQL and stay there after `inbaid` restarts. Without one they stay in the process.

## Retention

`GET /v1/retention` and `PUT /v1/retention`, operator only, read and set how many days mail is kept. Zero keeps it. The longest period is 36500 days, about 100 years: `PUT` answers more, or a number below zero, with `400` and stores nothing.

`POST /v1/retention/run` deletes mail older than that period. A message with no received time is kept. When one inbox fails, the others are still done, and the answer is the error.

## Audit log

`GET /v1/audit` lists actions that:

- created or registered an agent
- created or revoked a connection
- issued or revoked an agent key
- changed the connect code or refused one
- granted or revoked a permission
- suspended or resumed an agent
- created an inbox with `POST /v1/inboxes` or deleted one
- shared an inbox or took a share back (`inbox.share`, `inbox.unshare`)
- issued or used a reconnect code
- set a sender allowlist or a storage quota
- added, opened, or closed a mail domain
- set a retention period or deleted mail by retention

An agent that creates, deletes, or shares an inbox, or sets an allowlist or a quota, is recorded under its own id. A bulk generate is not recorded. A share, an unshare, an allowlist, or a quota call that changes nothing is not recorded either.

Audit rows are never deleted.

`after` is the last id the caller has seen. The response includes `next` when another page remains. An agent token is `403`.

The log does not contain secrets or message bodies. When `inbaid` has a database (`databaseUrl` in the config file, or `INBAI_DATABASE_URL`), the log is in PostgreSQL. Without one it stays in the process.

## Errors

Errors use `application/problem+json` with `type`, `title`, `status`, and `detail`. A `400`, `401`, `403`, `404`, `409`, `413`, `422`, `429`, `501`, or `503` says why in `detail`. A `503` comes from the event store, registration, the domain list, the credential store, or a busy mail server.

A JSON body may hold only the fields its route documents.

| Status | When | `detail` |
| --- | --- | --- |
| `400` | A JSON body has any other field. | `unknown field "<name>"` |
| `400` | The body is not JSON. | `request body is not JSON` |
| `404` | The inbox does not have that message id, on get, attachment, and reply, after the grant check. In IMAP mode also on delete, when the id is from before the mailbox was recreated on the mail server or is in another form than list returns. | `message was not found: <messageId>`. For an id from before the mailbox was recreated, the reason follows. |
| `404` | The mail server reports that it has no inbox with that id, on the quota and message routes and on inbox delete, after the grant check. | `inbox was not found` |
| `404` | The mail server has no inbox with that id, on a grant, a share, a sender allowlist that is not empty, an inbox retention setting, or a new webhook, after the permission check. Nothing is stored. | `not found: no inbox has id <id>` |
| `429` | A send is over a daily send limit. `Retry-After` is the seconds to the next 00:00 UTC. | `send limit reached: 500 sends a day for this inbox; resets at 00:00 UTC`, or the same for `this sender domain` or `this server` |
| `429` | A send is over the per-minute limit for its recipient domain. `Retry-After` is the seconds to the next UTC minute. | `send limit reached: 60 sends a minute to <domain>; try again in a minute` |
| `429` | An email has more recipients than a send limit allows. There is no `Retry-After`. | `the email has 12 recipients that count as sends, and the limit is 10 sends a day for this inbox; send it to fewer recipients` |
| `429` | An agent already has 5 bulk jobs waiting or running. There is no `Retry-After`. | `job limit reached: an agent may have 5 bulk jobs waiting or running; wait until one ends` |
| `429` | A send limit is `0`. There is no `Retry-After`. | `sending is turned off on this server` |
| `429` | The agent already has 10 open calls that wait on [`GET /v1/events`](events.md#feed) or `wait_for_message`. There is no `Retry-After`. | `this agent already has 10 open waiting calls, the most it may have; wait for one to end, then call again` |
| `502` | The mail server refuses a send or a delete. | `mail server refused the request:` followed by the server's reason, such as `overQuota` or `forbiddenFrom` |
| `502` | Any other failure. | `internal error, see the server log for request id <id>` |
| `503` | The mail server had too many calls at the same moment. It changed nothing, so a send was not sent or counted. Send the call again after `Retry-After: 2` seconds. | `the mail server is busy, try again` |

The id is the response's `X-Request-Id`, and the operator finds the cause on that request's log line. An MCP tool error shows the same text.

> [!NOTE]
> After 10 refused bearers or wrong connect codes from one address in a minute, that address gets `429` with `Retry-After: 60`. This applies on `/v1/*`, `/mcp`, `POST /v1/register`, and the sign-in page until the minute has passed.

The token form at `POST /oauth/token` is at most 8 KiB. A larger body is `413` with `{"error":"invalid_request"}`.

## Register with a connect code

`POST /v1/register` with `{"code":"7K2M-9X4Q-1D8F-3HJW","label":"research assistant"}` registers a new agent. It needs no bearer.

The answer is `201` with `Cache-Control: no-store` and these fields:

- `agent`, the id the server generated. The id is `agent-` and 12 characters.
- `key`, an agent key shown once.
- `mcpUrl`, the server's public URL followed by `/mcp`.

The agent holds `inbox:create` on `*` and nothing else. `label` is optional, at most 60 characters after control characters are removed (`400` otherwise), and is shown to the operator.

The code is compared without case, and dashes and spaces are ignored. `O` reads as `0`, and `I` and `L` read as `1`.

The body is at most 4 KiB.

| Status | When |
| --- | --- |
| `400` | The body has a `name`, `agent`, `id`, or any other field. The `detail` is `unknown field "<name>"`, and nothing is registered. |
| `400` | The body is not JSON. The answer is `request body is not JSON with "code" and "label"`. |
| `401` | A wrong code, and any code while the operator has turned registration off. The answer is `the connect code is wrong or registration is off`. That `401` has no `WWW-Authenticate` header. |
| `403` | The server is at its agent limit. |
| `413` | The body is larger than 4 KiB. |
| `503` | The server has no PostgreSQL, or runs the IMAP backend. |

A missing or rejected bearer on `/v1/*` or `/mcp` is `401` with a `detail` that names `POST <public URL>/v1/register`.

### Reconnect an agent

A reconnect code from `POST /v1/agents/{name}/reconnect` is sent as `code` too. It registers no agent. The answer is `201` with the code's existing agent as `agent` and a new agent key for it, labelled `reconnect`.

`label` is ignored, though more than 60 characters is still `400`. The code works once, within 15 minutes, while registration is off and at the agent limit.

- A used or expired code, or one whose agent is suspended, gets the same `401` as a wrong code.
- An agent that already holds ten keys that are not revoked gets `429`, and the code stays unused.

`POST /v1/agents/{name}/reconnect`, operator only, makes that code and answers `201` with `agent`, `code`, and `expiresAt`, with `Cache-Control: no-store`. A new code replaces the agent's unused earlier one.

| Status | When |
| --- | --- |
| `404` | No client credential, key, registration, or connection names the agent. |
| `409` | The agent is suspended. |
| `503` | Registration is not available. |

### List agents

`GET /v1/agents`, operator only, lists agents by name. Each has `agent`, `label`, `registered`, `createdAt`, `suspended`, and `inboxesOwned`. It pages with `limit` and `cursor` as the inbox list does, and is `501` without PostgreSQL.

### Delete an agent

`DELETE /v1/agents/{name}`, operator only, removes the agent with its credentials, keys, registration, connections, reconnect codes, grants, webhooks, bulk jobs, and suspension, and answers `204`. Audit rows stay, and the delete writes an `agent.delete` row. An access token issued before the delete is `401` on its next call.

| Status | When |
| --- | --- |
| `400` | The name is `operator`. |
| `403` | An agent calls the route, also for its own name. |
| `404` | No client credential, key, registration, connection, grant, or suspension names the agent. |
| `409` | The agent owns an inbox. The answer names those inboxes, and nothing is deleted. |

What goes and what stays is in [Delete an agent](../guides/agents.md#delete-an-agent).

## Sign-in clients

**Experimental.** This can change or go away between beta versions without an Upgrade line. See [What beta promises](../contributing/releasing.md#what-beta-promises).

### Register a sign-in client

`POST /oauth/register` registers a public OAuth client for sign-in, as RFC 7591 describes. It needs no bearer. The server reads `redirect_uris`, 1 to 10 of them, and `client_name`, and ignores every other field.

The answer is `201` with `client_id` and no secret. It always names `token_endpoint_auth_method` `none`, the `authorization_code` and `refresh_token` grants, and the `code` response type, whatever the request asked for.

A redirect URI is `https`, or `http` on `localhost`, `127.0.0.1`, or `[::1]`. It has no fragment and no user name or password, and its host is a DNS name or an IP address.

There is no limit on registrations a minute or a day. The server keeps at most 10000 clients. When it holds that many, a registration removes the oldest client that no sign-in used, whatever its age.

| Status | When |
| --- | --- |
| `400` with `{"error":"invalid_redirect_uri"}` | Any other redirect URI. |
| `400` with `invalid_client_metadata` | The body is not JSON. |
| `413` | The body is over 16 KiB. |
| `429` with `Retry-After: 60` | The server holds 10000 clients and a sign-in used every one of them. |

A client can skip registration: its `client_id` is then the `https` URL of a client ID metadata document. That document's `client_id` is its own URL, it lists `redirect_uris`, and it has no client secret.

### The sign-in page

`GET /oauth/authorize` is the sign-in page of the authorization code grant. A request needs `response_type=code`, `client_id`, `redirect_uri`, `code_challenge`, and `code_challenge_method=S256`, and may carry `state` and `resource`.

`resource`, when present, is the public URL followed by `/mcp`. `scope` is ignored: scopes carry no permission.

| Fault | Answer |
| --- | --- |
| The client or the redirect URI cannot be trusted, or a parameter is repeated, or `state` is over 1000 bytes | An error page and no redirect. |
| Any other fault | A `303` to the redirect URI with `error`, `error_description`, `state`, and `iss`: `unsupported_response_type`, `invalid_request` for missing or bad PKCE, or `invalid_target`. |

The page posts the connect code, or a reconnect code, to `POST /oauth/authorize`. A correct code is answered with status `200` and a page that sends the browser on to the redirect URI with `code`, `state`, and `iss`, by a refresh and a link. `iss` is the public URL.

The answer to the form is a page and not a redirect. This is because a browser applies the page's `form-action` rule to every redirect that follows a form post, and a client's redirect URI often redirects again. The page allows its form to post to this server only.

### What sign-in needs

Sign-in needs PostgreSQL, the Stalwart backend, and a public URL that is `https` or `http` on a loopback host. Without them:

- `POST /oauth/register` is `503`.
- The page says sign-in is not available.
- The metadata names no `authorization_endpoint` or `registration_endpoint`.

### Protected-resource metadata

`/.well-known/oauth-protected-resource` and `/.well-known/oauth-protected-resource/mcp` both name the public URL followed by `/mcp` as `resource`. A `401` on `/mcp` points at the second in `WWW-Authenticate`, and a `401` on `/v1/*` at the first.

### Exchange the code and refresh

`POST /oauth/token` with `grant_type=authorization_code` takes `client_id`, `code`, `redirect_uri`, and `code_verifier`, and may take `resource`. The code must be unused, at most 60 seconds old, and issued to that client and redirect URI. `code_verifier` must be the PKCE verifier of the challenge the authorization request sent.

The answer has `access_token`, `token_type` (`bearer`), `expires_in` (`600`), and `refresh_token`, with `Cache-Control: no-store`.

`grant_type=refresh_token` takes `client_id` and `refresh_token`, and may take `resource`. It answers the same way, with a new refresh token in place of the one sent. A refresh token lives 90 days.

- A code sent a second time revokes the connection it made. So does a replaced refresh token sent more than 30 seconds after it was replaced.
- A connection that was issued 30 refresh tokens in the last minute, the code exchange included, gets `invalid_grant` on its next refresh. The connection stays, and the same refresh token works once the minute has passed.

| Answer | When |
| --- | --- |
| `400` with `{"error":"invalid_grant"}` and an `error_description` | A code or refresh token is refused. |
| `400` with `invalid_target` | A `resource` other than the public URL followed by `/mcp`. |
| `400` with `invalid_request` | A parameter is missing or repeated. |
| `400` with `unsupported_grant_type` | Both grants, on a server that does not offer sign-in. |
| `503` with `temporarily_unavailable` | The server cannot read the sign-in state. |

### Sign-in tokens

The access token from these grants names the public URL followed by `/mcp` as its audience. It works on `/mcp` and is `401` on every `/v1/*` route. On `/mcp` it is `401` once its connection is revoked or its agent is suspended.

A client credential token and an agent key work on both, as before.

### Connections

`GET /v1/connections`, operator only, lists the connections sign-in made, revoked ones included. Each has `id`, `agent`, `clientId`, `clientHost`, `createdAt`, `lastUsedAt`, and `revokedAt`. `agent` keeps one agent's connections, and `limit` and `cursor` page the list.

`DELETE /v1/connections/{id}` revokes one and answers `204`, also when it was already revoked. An unknown id is `404`. Both are `501` without PostgreSQL.

## Next steps

- [MCP](mcp.md): the separate MCP transport.
- [Events](events.md#webhooks): signed webhooks.
- [Agent credentials](../guides/agents.md#operator-token): how the operator uses the operator token.
- [More mail domains](../guides/public-host.md#more-mail-domains): how the operator adds and opens domains.
