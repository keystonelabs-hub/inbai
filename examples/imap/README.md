Status: current — IMAP mode is experimental.

# IMAP and SMTP

**Experimental.** This can change or go away between beta versions without an Upgrade line. See [What beta promises](../../docs/contributing/releasing.md#what-beta-promises).

This backend is for a mail server that already has the mailboxes. It does not create accounts. Stalwart remains the backend that provisions them.

`inbaid serve` uses this backend when `INBAI_MAIL=imap`. The account file is JSON. The object key is the account id the API uses, and it is the value passed as `inbox` to MCP.

```json
{
  "ada": {"user": "ada@example.com", "password": "the-mailbox-password"}
}
```

Keep that file mode `0600`. Operate this server with the CLI by exporting the same `INBAI_OPERATOR_TOKEN` in the shell where you run `inbai`. `inbai agent create` and `inbai agent grant` then work, and the inbox id in a grant is the object key from this file.

If every call fails and the server log says the server closed the connection during `LOGIN`, the account is not allowed to log in over IMAP. The accounts in the file must be allowed to. Inboxes created by inbAI's Stalwart mode are not, because Stalwart mode talks JMAP, so IMAP mode is for the mailboxes of an existing mail server.

```sh
# At least 32 characters
export INBAI_OPERATOR_TOKEN="$(openssl rand -hex 32)"
export INBAI_MAIL=imap
export INBAI_DOMAIN=example.com
export INBAI_IMAP_ADDRESS=mail.example.com:993
export INBAI_SMTP_ADDRESS=mail.example.com:587
export INBAI_IMAP_SECURITY=tls
export INBAI_SMTP_SECURITY=starttls
export INBAI_IMAP_ACCOUNTS=/path/to/accounts.json
export INBAI_AUTHSERV_ID=mail.example.com
inbaid serve
```

Port 993 is IMAP over TLS. Port 587 is SMTP submission, which starts in plaintext and upgrades with STARTTLS. Both modes are the defaults for those ports, so the two `SECURITY` lines can be left out. At startup `inbaid` prints the mode it uses for each server.

## Transport security

| Setting | Values | Default |
| --- | --- | --- |
| `INBAI_IMAP_SECURITY` | `tls`, `starttls`, `none` | `tls` for port 993, `starttls` for port 143 |
| `INBAI_SMTP_SECURITY` | `tls`, `starttls`, `none` | `tls` for port 465, `starttls` for ports 587 and 25 |
| `INBAI_ALLOW_PLAINTEXT_AUTH` | `1` | unset |
| `INBAI_IMAP_TLS_INSECURE` | `1` | unset |

- `tls` starts TLS before the first protocol byte.
- `starttls` connects in plaintext and runs `STARTTLS` before it logs in. If the server does not offer `STARTTLS`, the request fails. The password is not sent, and the connection does not fall back to plaintext.
- `none` sends the mailbox password in plaintext. It is allowed only for `localhost`, `127.0.0.0/8`, and `::1`. For any other host, startup stops unless `INBAI_ALLOW_PLAINTEXT_AUTH=1` is set.
- A port without a default, such as 3143, needs an explicit setting, or startup stops.

`inbaid` verifies the server certificate against the system roots and the host name in the address. `INBAI_IMAP_TLS_INSECURE=1` turns that check off for both servers, and `inbaid` prints a warning when it is set. `INBAI_TLS_INSECURE` is for the Stalwart certificate only. It is ignored in IMAP mode, and `inbaid` says so at startup when it is set.

`INBAI_IMAP_TLS=1` is deprecated. It means `INBAI_IMAP_SECURITY=tls` and `INBAI_SMTP_SECURITY=tls` for each one that is not set, and `inbaid` prints a deprecation notice at startup. Implicit TLS does not work on port 587, so a deployment that uses port 587 with `INBAI_IMAP_TLS=1` needs `INBAI_SMTP_SECURITY=starttls`.

When the SMTP server refuses the sender, a recipient, or the message, the API error shows the reply code and the server's text, for example `mail server refused the request: 550: 5.1.1 no such user`. When an email has several recipients and the server refuses one, the email goes to none of them, and the error names that address. Connection and login failures are logged on the server and not shown to the caller.

When the IMAP or the SMTP server refuses an account's login, `inbaid` answers each read and each send of that account with the same error for 15 minutes, without a new login. One refusal holds back both, because an account has one password for both servers. When that password worked on the other server in the last 15 minutes, only the refused kind is held back, so an account that may read but not send keeps its reads and events. When both are held back, the kind that was not refused is tried first, so a send can wait up to 30 minutes when nothing has been read, and a read when nothing has been sent. A send that is held back is not sent and does not count toward the send limits. Many mail servers ban an address after repeated failed logins, and count all accounts together. A common rule is a ban at 5 in 10 minutes. The wait holds for each account, so five or more accounts with a wrong password, or three whose password was just changed on the mail server, can still reach that. After you correct the password in the account file, restart `inbaid`: it then tries at once. If you correct it on the mail server, reads and sends work again after the wait, or at once after a restart. From an SMTP server, the replies 535, 534, and 525 are a refused login. Any other failure can be a fault that passes, so the next call tries again: the server closes the connection, or answers `NO [UNAVAILABLE]`, `BAD`, 454, or 550.

When several calls for one account come at the same moment, the first logs in alone and the others wait for its result. A refused password is then tried once, not once for each call. A read waits at most 20 seconds for the login of a send, and a send for that of a read. It then logs in to its own server, so a server that does not answer does not stop the other one. When a request ends while its login waits for an answer, that login goes on for up to 30 seconds, so that a refusal in that time is still remembered. Nothing is sent or read after it. When several requests end like this at once, only one of their logins goes on. For a minute after a good login, calls log in side by side, so a password that changes in that minute can be tried by several calls at once.

A mail server that sends nothing, or takes no data, for 60 seconds ends the call. A slow transfer that keeps moving is not cut. After a whole message is sent, `inbaid` waits up to 10 minutes for the SMTP server's reply, also when the request is cancelled.

`INBAI_AUTHSERV_ID` is the authserv-id your mail server writes in the `Authentication-Results` headers it adds, usually its host name, for example `mail.example.com`. A message read reports SPF, DKIM, and DMARC only from the top-most header with that authserv-id. When it is unset, a message read reports none of them. See [untrusted mail](../../docs/agents/untrusted-mail.md).

The event cursor is `uidvalidity:uidnext`. A new UID is a created event. A message that is deleted is not reported, because a UIDNEXT cursor cannot see it. If the server changes UIDVALIDITY, the feed records a `resync` event and moves the cursor to the mailbox's current state. Message ids from before are then not found. List the inbox to catch up and to get the new ids. See [Events](../../docs/agents/events.md#feed).

A message id is `<uidvalidity>.<uid>`, for example `1735300000.42`: the mailbox's UIDVALIDITY and the message's UID. When the mailbox is recreated on the mail server, for example by a restore, the server gives it another UIDVALIDITY and its messages get new ids. Read, reply, and delete answer `404` for an id from before, and a list or search cursor from before answers `400`. List the inbox again. inbAI needs the UIDVALIDITY: when the mail server does not name it as it opens the inbox, list, search, read, reply, and delete fail, new mail gives no events, and the server log says why.

List, search, and get return the decoded subject and the time the server received the message. Get also returns the text a person sees in a mail app, the ids in `Message-ID`, `In-Reply-To`, and `References`, and the `From` and `Reply-To` headers as the server stores them. The text is at most 1 MiB. A longer one is cut, and the message has `textTruncated` set to true. Text that a person would not see is left out, and the message then has `hiddenTextRemoved` set to true: see [IMAP mode](../../docs/agents/untrusted-mail.md#imap-mode). Attachments of a received message are not listed. An attachment on send is a MIME part.

Mail is sent as the account's `user`, so `user` must be an email address. This backend has no alias list. A `from` other than `user` is refused with `403`. `inbai inbox list` and the MCP tool `list_inboxes` show `user` as the address of the account, also when its domain is not `INBAI_DOMAIN`. Give the `inbai message` commands the full address of such an account.

## Retention

Retention is off in IMAP mode. `inbaid` does not delete mail unless you turn retention on. `GET /v1/retention` reports `0` days.

To turn it on, set `INBAI_RETENTION_DAYS` to a number of days before `inbaid serve`, or run `inbai retention --days <n>`. A period set with `inbai retention` overrides `INBAI_RETENTION_DAYS`, and without `INBAI_DATABASE_URL` it lasts only until `inbaid` restarts. `INBAI_RETENTION_DAYS=0` keeps mail. A negative or non-numeric value, or one above 36500, stops startup.

Warning: once retention is on, `inbaid` permanently deletes every INBOX message older than the period in every account in the account file. The first sweep runs when `inbaid` starts, and later sweeps run about once an hour. The messages are flagged `\Deleted` and expunged on the mail server. They cannot be recovered from inbAI.
