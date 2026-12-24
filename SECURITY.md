Status: current

# Security

Report a vulnerability in private. Do not open a public issue, and do not describe the problem in a pull request.

Use a [GitHub private security advisory](https://github.com/keystonelabs-hub/inbai/security/advisories/new).

If you cannot use GitHub, write to support@inbai.org and ask for a private channel. Put no details of the problem in that mail.

In the advisory or the private channel, include what is affected, how to reproduce it, and the impact you expect. The maintainers listed in [GOVERNANCE.md](GOVERNANCE.md) will acknowledge the report and agree on a fix before anything is disclosed.

A report about the mail design is welcome if it describes a concrete flaw.

## Known limits

inbaid trusts the client address it gets from programs on the same server. The limit on failed credentials and the address in the log do not protect against other users of that server.

## Supported versions

Only the newest release gets security fixes. Upgrade to get a fix. What else beta promises is in [What beta promises](docs/contributing/releasing.md#what-beta-promises).
