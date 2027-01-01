Status: current

# Domain setup

This page is the reference for the DNS records inbAI needs, how to check them, deliverability, and the outbound relay. To go from a rented server to a working mail host, follow [Run inbAI on a public host](public-host.md), which links here.

## The records

Two groups of records matter.

| Record | Name | Where it comes from |
| --- | --- | --- |
| `A` | The mail host, such as `mail.agents.example.com` | You create it. It points at the server's public IPv4 address. `inbai doctor` checks that the name resolves. |
| `A` | The API host, such as `api.agents.example.com` | You create it. `inbai init --public` prints it. Caddy needs it to obtain a certificate. |
| `PTR` (reverse DNS) | The server's IP address | Your server provider sets it, to the mail host name. `inbai doctor` checks it. |
| `MX`, `TXT` (SPF, DKIM, DMARC), and the client and certificate records | The domain and names under it | `inbai domain add` prints them. Stalwart computes them. |

`inbai domain add` prints only the last row. The first three depend on your server, so you set them yourself. The mail host name is `mail.<domain>` unless you gave `--hostname` to `inbai init`.

Not every record that Stalwart computes is needed on an inbAI host. `inbai domain add` and `inbai init --public` sort them:

| Need | Records |
| --- | --- |
| Required | The `A` record of the API host, `MX` at the domain, the SPF `TXT` records at the domain and at the mail host, the DKIM `TXT` records under `_domainkey`, and the DMARC `TXT` record at `_dmarc`. |
| Optional | The TLS report `TXT` record at `_smtp._tls`, and any record not named in this table. |
| Not needed | The `SRV` records for mail clients (`_imaps`, `_pop3s`, `_submissions`, `_caldavs`, `_carddavs`, `_jmap`), the `CNAME` records `autoconfig`, `autodiscover`, `ua-auto-config`, and `mta-sts`, and the `TXT` records at `_mta-sts` and `_ua-auto-config`. Agents use the inbAI API, not a mail client, and MTA-STS needs Stalwart on port 443; see [Ports and MTA-STS](#ports-and-mta-sts). |

`inbai domain add` prints the required and the optional records as two tables and counts the rest. `init --public` prints the required records in the same table, names the optional ones, and counts the rest.

With `--json`, each item of `checks` (`domain add`) and of `mailDnsRecords` (`init`) has `"required": true` or `false`.

## Print and check the records

`inbai domain add` reads the zone file Stalwart computed for the domain and checks each MX and TXT record in public DNS. Add the records at your DNS provider, then run the command again.

```sh
inbai domain add
```

Expected, for the domain `example.com` with the mail host `mail.example.com`, before the records are published:

```text
DNS records for example.com
Add them in the DNS zone example.com. Host is the name without the zone, and @ is the zone itself.

Required
  TYPE  HOST                            PRIORITY  STATUS         VALUE
  MX    @                               10        not published  mail.example.com.
  TXT   @                                         not published  v=spf1 mx -all
  TXT   mail                                      not published  v=spf1 a -all
  TXT   v1-ed25519-20261216._domainkey            not published  v=DKIM1; k=ed25519; h=sha256; p=MCow...
  TXT   v1-rsa-20261216._domainkey                not published  v=DKIM1; k=rsa; h=sha256; p=MIIB...IDAQAB
  TXT   _dmarc                                    not published  v=DMARC1; p=reject; rua=mailto:postmaster@example.com

Optional
  TXT   _smtp._tls                                not published  v=TLSRPTv1; rua=mailto:postmaster@example.com

Type each value as one line, without quotes. Some panels keep MX in a separate mail section.
Not needed on this host: 12 records for mail clients and MTA-STS. inbai domain add --domain example.com --format zone prints every record as a zone file.

6 required records are not published yet. Add them, wait 10 to 30 minutes, then run this command again. inbai doctor --domain example.com runs the full check.
```

The DKIM values are shortened here. The real RSA value is about 400 characters long. Type each value whole, as one value, even where the terminal wraps it.

### Host and the DNS zone

`Host` is the record name without the DNS zone, which is the form most DNS panels want. `@` is the zone itself. A name outside the zone, such as the mail host of another domain, is printed in full with a final dot.

The command finds the zone with an NS lookup: it starts at the domain and goes up one label at a time, and the first name with NS records is the zone. It never asks for a top-level name such as `com`. The header line always names the zone it used.

For `agents.example.com` in the zone `example.com`, `Host` is `agents`, `mail.agents`, `v1-rsa-20261216._domainkey.agents`, and `_dmarc.agents`.

> [!NOTE]
> For a domain that is not registered yet, the lookup can pick the wrong zone, and when no name answers, the command uses the domain itself and says so. `--dns-zone` sets the zone by hand.

### Status and the closing lines

Each record gets one status:

| Status | Meaning |
| --- | --- |
| `published` | This machine sees the record with the expected value. |
| `not published` | This machine does not see the record yet. |
| `mismatch` | A record exists at that name, but its value differs. |
| `lookup failed` | The DNS query itself failed, so the record is unknown. |

The command exits 0 for every status, because the first run happens before the records exist. Below the tables it says what to do next:

| Line | When |
| --- | --- |
| `<n> required records are not published yet.` | Some required records do not have the status `published`. |
| `All required records are published.` | Every required record is published, and the zone has DKIM records. |
| `DKIM: not ready yet.` | The zone has no DKIM record yet. Stalwart makes the keys in the background right after it creates a domain. The run that creates the domain checks every second for up to 30 seconds before it prints this line. Run the command again in a minute. |
| A line about `v=spf1` | A record has the status `mismatch`. Keep unrelated records at that name, but a name may have only one SPF record, so change the existing one instead of adding a second. |

### Flags

| Flag | Effect |
| --- | --- |
| `--domain` | Selects a domain other than the one stored by `inbai init`. |
| `--dns-zone` | Sets the DNS zone that `Host` is relative to, and skips the NS lookup. It must be the domain or a parent of it, or the command exits 2. |
| `--format` | `table`, the default, prints the tables above. `zone` prints the zone file as Stalwart computed it, then one `<name> <type>: <status>` line per MX and TXT record, as earlier versions did. Any other value exits 2. With `zone`, a zone without DKIM records also prints the `DKIM: not ready yet` line on standard error, so standard output stays as it was. |
| `--json` | Prints JSON. It does not depend on `--format`. |
| `--config` | Selects the config file. |
| `--tls-insecure` | Skips certificate verification for a host that is not localhost. On localhost, the command instead checks the certificate `inbai init` installed in Stalwart, also with this flag. Until a rerun of `init` has stored `stalwartCertSha256` in `config.json`, localhost skips verification. |

With `--json`, the output has `zone` (the zone file), `created`, `checks`, `dnsZone` (the zone `Host` is relative to), `dkimReady` (`true` when the zone has a DKIM record), and `domain` when `inbaid` listed the domain. Each item of `checks` has `name`, `type`, `status`, `host`, `value`, and `required`, and an MX item also has `priority` as a number.

When the server does not have the domain, `inbai domain add` creates it in Stalwart and prints `Created domain <name> in Stalwart.` (`"created": true` with `--json`). It creates only the domain you named.

On that run it waits up to 30 seconds for the DKIM keys, because Stalwart makes them a moment after the domain exists, and prints `Waiting for the DKIM keys...` on standard error. A domain that already exists gets no wait.

It then asks the running `inbaid` to put the domain on its list. It exits 1 when `inbaid` does not answer, after it printed the records. How agents get to use the domain is in [More mail domains](public-host.md#more-mail-domains).

The check covers MX and TXT records, which is where SPF, DKIM, and DMARC are published.

`inbai doctor` fails on a required record that is missing. It shows an optional record without failing, and leaves out the ones inbAI does not need.

Reverse DNS, port 25, TLS, and blocklists are checked by [`inbai doctor`](troubleshooting.md#inbai-doctor). `inbai doctor` only reads. For a domain Stalwart does not have, it reports `domain is not configured in Stalwart` with the fix `inbai domain add --domain <name>` and exits 1.

## Deliverability

Publishing the records is necessary for other servers to accept your mail, but it does not guarantee that they do. What `inbai doctor` checks for you:

- SPF, DKIM, and DMARC records are published, as `TXT` lines.
- The server's address has reverse DNS that equals the mail host name.
- The address is not listed on Spamhaus ZEN or SpamCop. If it is, request removal from that list before you send mail. Blocklists are queried for IPv4 addresses only. An IPv6 address is listed as `not checked` and does not fail the run.

`doctor` does not send a message and cannot tell you whether a receiving provider puts your mail in spam. A new server address has no sending history, so start with small volumes of mail that people expect.

## A domain that already has mail

A domain has one set of MX records. If `example.com` already receives mail through a provider such as Google Workspace or Microsoft 365, its MX records point to that provider. Pointing them at inbAI moves all of the domain's mail to inbAI, and the provider stops receiving it.

Give inbAI a subdomain instead, such as `agents.example.com`:

```sh
inbai init --public --domain agents.example.com
inbai domain add
```

On a server that is already set up, skip `init` and run `inbai domain add --domain agents.example.com`.

Every record that `inbai domain add` prints sits at or under the subdomain. None of them clash with the provider's records:

| Record | Name | Provider record it leaves alone |
| --- | --- | --- |
| MX | `agents.example.com` | MX on `example.com` |
| SPF | TXT on `agents.example.com` | SPF on `example.com` |
| DKIM | TXT on `<selector>._domainkey.agents.example.com` | DKIM keys under `_domainkey.example.com` |
| DMARC | TXT on `_dmarc.agents.example.com` | DMARC on `example.com`; the subdomain's own record takes precedence for subdomain mail |

Many DNS providers add the zone name to each record name for you. `inbai domain add` finds the `example.com` zone and prints `Host` in that form: enter `agents`, not `agents.example.com`. Before you save, check that no new record and no changed record is at `example.com` itself, which the table shows as `@`.

Agent addresses then look like `support@agents.example.com`. The subdomain also keeps agent sending reputation apart from the domain people use.

inbAI does not set up addresses on `example.com` itself while another provider receives that domain's mail. That would need routing rules at the provider, the inbAI host in the domain's SPF record, and a separate DKIM selector, and a mistake in any of them affects delivery of the domain's other mail.

## Ports and MTA-STS

The ports are listed in [Run inbAI on a public host](public-host.md#ports). In short, with `inbai init --public`, Stalwart publishes SMTP on port 25 and Caddy serves the API host over HTTPS on port 443, with port 80 for its certificate.

Stalwart's own HTTPS listener stays on `127.0.0.1`. So the client and certificate records in the zone file, such as an MTA-STS policy host, name a host that does not serve them: port 443 there is Caddy, which has no certificate for that name.

A sending server that cannot fetch an MTA-STS policy delivers with opportunistic TLS. The certificate Stalwart generates is not one public clients trust, so such a policy could not be fetched from it either. If you gave Stalwart a trusted certificate, a sender keeps a policy it cached until the policy's `max_age` runs out.

`inbai init` installs one certificate of its own in Stalwart, for the name `stalwart.inbai.internal`. Only `inbaid` and `inbai` ask for that name, and they use it to know that they talk to the mail server `init` set up. Other clients keep the certificate you gave Stalwart, as long as it covers the mail host name or is the `defaultCertificateId` in Stalwart's system settings.

## Outbound mail

With no relay, Stalwart delivers mail for other domains to their MX hosts. `inbai domain relay` replaces that path with one authenticated SMTP server. Mail for a domain this server hosts still stays local.

```sh
export INBAI_OPERATOR_PASSWORD='the-operator-password'
export INBAI_RELAY_PASSWORD='the-relay-password'
inbai domain relay --host smtp.example.net --user mailer --port 587
```

After Docker-mode `inbai init`, the operator password is stored in `config.json`, so you can leave out `INBAI_OPERATOR_PASSWORD`.

The connection to the relay must be encrypted, and the relay must have a valid certificate for the name in `--host`:

- When the relay offers no encryption, the mail is not sent. It bounces to the sender at once. Stalwart has no setting that makes it wait.
- When the certificate is not trusted, has expired, or is for another name, the mail waits and Stalwart tries again. It is sent when the certificate is valid, and bounces to the sender when its time in the queue runs out.

For a relay without encryption on a private network, add `--allow-unencrypted`. The relay password and the mail are then sent unencrypted when the relay offers no STARTTLS. For a private relay whose certificate is not publicly trusted, add `--allow-invalid-certs`.

`inbai domain relay --off` restores MX delivery. Use a relay when your provider blocks outbound port 25. The relay carries outbound mail only: inbound mail still arrives on port 25 of your server. The command and the passwords are described in [CLI](cli.md#domain-relay). Neither Compose stack runs a relay. Point this command at a relay your provider or you operate.

## Next steps

- [Run inbAI on a public host](public-host.md)
- [More mail domains](public-host.md#more-mail-domains)
- [`inbai doctor`](troubleshooting.md#inbai-doctor)
- [CLI: domain relay](cli.md#domain-relay)
