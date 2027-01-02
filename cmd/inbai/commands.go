// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"
	"os"

	"github.com/keystonelabs-hub/inbai/cmd/internal/cli"
	"github.com/keystonelabs-hub/inbai/internal/version"
)

var configEnvVar = cli.EnvVar{Name: configEnv, Text: "config file when --config is not given"}

// program is the inbai command table. Dispatch, help, and
// docs/reference/cli.md all read it. A new command needs a row here.
var program = &cli.Program{
	Name:    "inbai",
	Summary: "Operator CLI for inbAI, self-hosted email for AI agents.",
	Sections: []cli.Section{
		{Title: "Setup", Names: []string{"init", "upgrade", "doctor", "domain", "service"}},
		{Title: "Inboxes", Names: []string{"inbox create", "inbox list", "inbox delete", "inbox generate", "inbox allowlist", "inbox quota"}},
		{Title: "Mail", Names: []string{"message send", "message list", "message get", "message reply", "message delete", "message attachment"}},
		{Title: "Agents and access", Names: []string{"agent create", "agent list", "agent grant", "agent revoke", "agent suspend", "agent resume", "agent delete", "agent reconnect", "agent key", "agent credential", "connect-code", "connection", "login", "mcp serve"}},
		{Title: "Server data", Names: []string{"retention", "backup", "restore", "audit"}},
		{Title: "Other", Names: []string{"version", "help"}},
	},
	Footer: `Configuration:
  --config, else INBAI_CONFIG, else inbai/config.json in the user config folder.
  Credentials, first set wins: INBAI_OPERATOR_TOKEN;
  INBAI_CLIENT_ID with INBAI_CLIENT_SECRET; inbai login; config operatorToken.
`,
	DocsURL:  "https://github.com/keystonelabs-hub/inbai/tree/main/docs",
	Commands: commands,
}

var commands = []cli.Command{
	{
		Name:    "init",
		Summary: "Set up Stalwart, PostgreSQL, the domain, and config.json",
		Usage:   []string{"inbai init [--domain name] [--public [--api-host name] [--skip-preflight] [--no-service] | --local] [--no-docker] [--url url] [--api-url url] [--hostname name] [--stalwart-url url] [--stack-dir dir] [--new-install] [--config path] [--json]"},
		Description: "With Docker Compose, init writes a stack into <config-dir>/stack, starts PostgreSQL and Stalwart, " +
			"bootstraps the domain, and writes config.json with mode 0600. Ports bind to loopback unless --public is given. " +
			"A first run needs --domain. A rerun keeps the domain, the mail host name, the API host name and the ports it stored. A flag you leave out keeps its stored value. " +
			"A flag you give changes it, and init prints one line that says what changes.\n\n" +
			"--public publishes SMTP on port 25 and adds a Caddy container on ports 80 and 443 that obtains a certificate for " +
			"--api-host (default api.<domain>, or on a rerun the host it stored) and proxies it to inbaid on 127.0.0.1:8787. Stalwart's HTTPS stays on loopback. " +
			"init writes publicUrl https://<api-host> and prints the A record to publish. Public mode needs a Linux host. " +
			"Before it writes anything, --public checks that ports 25, 80 and 443 are free (an error), that outbound port 25 is open, " +
			"and that the mail host's reverse DNS matches (warnings); --skip-preflight skips these checks. " +
			"On a Linux host with systemd, init then runs inbai service install, using sudo when the user is not root, " +
			"so inbaid runs as a service and starts at boot. --no-service skips that. " +
			"When the service of a local install uses this config and has no active inbaid.socket, as an older version leaves it, it gets the socket the same way. If the service cannot be installed, " +
			"init still succeeds and says why. With --json, init does not prompt: it installs the service only when it is root or sudo needs no password.\n\n" +
			"On a host that is a public install, init without --public keeps the host public, as if --public was given, and prints one line that says so. " +
			"When only config.json says public and the stack does not publish its ports, init stops before it changes anything and asks for --public or --local. " +
			"Give --local to switch it back to a local trial: SMTP returns to loopback, the Caddy container is removed, and the publicUrl --public wrote is cleared " +
			"(a publicUrl set by hand stays). The inbaid service stays installed; inbai service uninstall removes it. " +
			"--local on a host that is not public changes nothing.\n\n" +
			"With --url or --no-docker, init bootstraps a Stalwart that is already running, using INBAI_RECOVERY_PASSWORD. " +
			"A rerun needs the same: without them, init stops before it changes anything. " +
			"Running init again keeps the domain, accounts, passwords, tokens, and retention already saved.\n\n" +
			"When the stack belongs to a finished install and init does not find its config, init stops before it changes anything. " +
			"Give the config with --config or INBAI_CONFIG. In external mode, and with --public unless --no-service is given, init stops when the inbaid service of this host uses another config, or when init cannot tell which one. " +
			"--new-install sets up a new install anyway: in the same Stalwart it replaces the API key and the operator password, so the earlier config stops working. " +
			"The new config keeps mail for 30 days, and inbaid deletes older mail as soon as it starts with it. " +
			"To keep older mail, stop the inbaid service and its socket if this host has them, give --no-service too, and change retentionDays in the new config before you start inbaid. 0 keeps all mail. " +
			"When Docker already has data of the same Compose project but the stack folder has no stack of it, init stops, also with --new-install. " +
			"A first run that did not finish needs no flag, but init stops when the containers of the project belong to a stack in another folder.",
		Env: []cli.EnvVar{
			configEnvVar,
			{Name: "INBAI_RECOVERY_PASSWORD", Text: "Stalwart recovery password; selects external mode"},
			{Name: "INBAI_OPERATOR_TOKEN", Text: "operator token, when the config has none yet"},
			{Name: "COMPOSE_PROJECT_NAME", Text: "Docker Compose project name"},
		},
		Examples: []string{
			"inbai init --domain example.com",
			"inbai init --domain example.com --public",
			"inbai init --domain example.com --public --api-host mcp.example.com",
			"INBAI_RECOVERY_PASSWORD=... inbai init --url http://127.0.0.1:8080 --domain example.com",
		},
		Run: initCmd,
	},
	{
		Name:    "upgrade",
		Summary: "Back up, install a newer release, and run init",
		Usage:   []string{upgradeUsage},
		Description: "upgrade is for an install that inbai init made in Docker mode, on Linux or macOS. It asks before it changes anything. " +
			"It downloads the newest release, or the one --version names, and checks it against checksums.txt. " +
			"The checksum file comes from the same release as the archive, so this detects a damaged or incomplete download. It does not detect a compromised release. " +
			"Then it makes a full backup as inbai backup --full does, and mail pauses for a short while during the copy. " +
			"It replaces inbai and inbaid in the folder of the running program and runs the new inbai init, which keeps every stored setting. " +
			"When inbaid is a systemd service, init also lets systemd hold its port, as inbai service install does. " +
			"When systemd runs inbaid, upgrade waits until inbaid answers and runs inbai doctor. Otherwise it says how to start inbaid again.\n\n" +
			"It uses sudo to write to a folder this user cannot write to, and for systemctl. " +
			"It does not go back to an older version and does not undo anything: when a step fails, it says what state the host is in and how to roll back. " +
			"For a Homebrew install, run brew upgrade inbai and then inbai init. For an install made with --url or --no-docker, use the install script.\n\n" +
			"upgrade exits 0 when every step passed, whatever doctor finds, and 1 when a step failed.",
		Examples: []string{"inbai upgrade", "inbai upgrade --dry-run", "inbai upgrade --version 0.2.0 --yes"},
		Run:      upgradeCmd,
	},
	{
		Name:    "doctor",
		Summary: "Check DNS, reverse DNS, port 25, TLS, and blocklists",
		Usage:   []string{"inbai doctor [--domain name] [--config path] [--tls-insecure] [--address ipv4] [--wait duration] [--json]"},
		Description: "doctor checks the MX and TXT records Stalwart publishes, reverse DNS, port 25, TLS on port 443, " +
			"and the Spamhaus ZEN and SpamCop blocklists. With publicUrl in the config, the TLS check is on the public URL's host, " +
			"which must also resolve to an IPv4 address, instead of on the mail host. " +
			"The A records of the mail host and the API host must point to this server's public IPv4 address: --address names it, " +
			"and without it doctor takes the public IPv4 addresses of this machine's interfaces. When it cannot know the address, " +
			"because the address is not on an interface or doctor runs on another machine, those lines say not checked and count as passed. " +
			"A last Registration line asks inbaid at the API URL whether agents can register with the connect code. " +
			"That line is for your information and never changes the exit code. doctor exits 0 when every check passes and 1 when one needs a fix. " +
			"With --wait 30m it checks again every 20 seconds until every check passes or the time runs out, and prints only the lines that changed.",
		Examples: []string{"inbai doctor", "inbai doctor --wait 30m", "inbai doctor --address 203.0.113.7", "inbai doctor --json"},
		Run: func(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
			return doctorCmd(args, stdout, stderr, getenv)
		},
	},
	{
		Name:    "domain",
		Summary: "Add mail domains, open them to agents, and route mail out",
	},
	{
		Name:    "domain add",
		Summary: "Add a domain, print its DNS records, and check them",
		Usage:   []string{"inbai domain add [--domain name] [--open] [--dns-zone zone] [--format table|zone] [--config path] [--tls-insecure] [--json]"},
		Description: "domain add creates the domain in Stalwart when it is missing, prints its DNS records, and checks the MX and TXT records.\n\n" +
			"It prints two tables, Required and Optional, with the columns Type, Host, Priority, Status and Value, and counts the records an inbAI host does not need. " +
			"Host is the name without the DNS zone, and @ is the zone itself. The zone is found with an NS lookup and named above the tables; --dns-zone sets it by hand.\n\n" +
			"--format zone prints the zone file and one status line per record instead, as earlier versions did. --json prints the same fields whatever --format says.\n\n" +
			"With --domain for a domain other than the config domain, it also puts the domain on the list of the running inbaid. " +
			"The domain is then operator-only: only the operator creates inboxes in it, with inbai inbox create --domain. " +
			"--open lets agents create inboxes in it too, as inbai domain open does.\n\n" +
			"When inbaid does not answer, the command says so and exits with 1. Running it again is safe, and it does not close a domain that is open.",
		Examples: []string{"inbai domain add", "inbai domain add --domain example.org", "inbai domain add --domain agents.example.com --dns-zone example.com", "inbai domain add --format zone", "inbai domain add --json"},
		Run: func(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
			return domainAdd(append([]string{"add"}, args...), stdout, stderr, getenv)
		},
	},
	{
		Name:        "domain list",
		Summary:     "List the mail domains and whether agents may use them",
		Usage:       []string{"inbai domain list [--config path] [--json]"},
		Description: "The config domain is first. A domain is open, so agents may create inboxes in it, or operator-only.",
		Examples:    []string{"inbai domain list", "inbai domain list --json"},
		Run:         domainList,
	},
	{
		Name:    "domain open",
		Summary: "Let agents create inboxes in a domain",
		Usage:   []string{"inbai domain open [--config path] [--json] <domain>"},
		Description: "Every agent that may create inboxes may then create them in the domain. The change applies to the next request, with no restart. " +
			"Publish the domain's DNS records first. To give one agent an inbox in a domain, leave the domain operator-only, " +
			"create the inbox yourself, and run inbai agent grant.",
		Examples:   []string{"inbai domain open example.org"},
		Positional: true,
		Run: func(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
			return domainOpen(true, args, stdout, stderr, getenv)
		},
	},
	{
		Name:        "domain close",
		Summary:     "Stop agents from creating inboxes in a domain",
		Usage:       []string{"inbai domain close [--config path] [--json] <domain>"},
		Description: "The domain is then operator-only. Inboxes that exist in it keep sending and receiving, and their grants do not change.",
		Examples:    []string{"inbai domain close example.org"},
		Positional:  true,
		Run: func(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
			return domainOpen(false, args, stdout, stderr, getenv)
		},
	},
	{
		Name:    "domain relay",
		Summary: "Send mail for other domains through an SMTP relay",
		Usage: []string{
			"inbai domain relay --host name --user name [--port n] [--config path] [--json]",
			"inbai domain relay --off [--config path] [--json]",
		},
		Description: "Mail for a domain this server hosts stays local. --off sends other domains to their MX hosts again. " +
			"The command signs in to Stalwart as operator@<domain>.",
		Env: []cli.EnvVar{
			configEnvVar,
			{Name: "INBAI_RELAY_PASSWORD", Text: "SMTP relay password"},
			{Name: "INBAI_OPERATOR_PASSWORD", Text: "operator password (default the one init stored)"},
			{Name: "INBAI_RECOVERY_PASSWORD", Text: "used when neither of the above is set"},
		},
		Examples: []string{
			"INBAI_RELAY_PASSWORD=... inbai domain relay --host smtp.example.net --user mailer",
			"inbai domain relay --off",
		},
		Run: func(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
			return domainRelay(append([]string{"relay"}, args...), stdout, stderr, getenv)
		},
	},
	{
		Name:    "service",
		Summary: "Run inbaid as a systemd service",
	},
	{
		Name:    "service install",
		Summary: "Install, enable, and start the inbaid systemd service",
		Usage:   []string{"inbai service install [--config path] [--inbaid path] [--dry-run] [--json]"},
		Description: "On a Linux host with systemd, install writes the packaged unit unchanged to /etc/systemd/system/inbaid.service " +
			"and a drop-in, /etc/systemd/system/inbaid.service.d/10-inbai.conf, that sets User= to the current user, INBAI_CONFIG to the config path, " +
			"and ExecStart= when inbaid is not at /usr/local/bin/inbaid. In the same way it writes inbaid.socket and inbaid.socket.d/10-inbai.conf, with the stored API address. " +
			"With that socket systemd holds the port, also while inbaid restarts. It enables both units, stops inbaid, starts the socket and starts inbaid. " +
			"When systemd holds the address already, it only restarts inbaid. Then it waits up to 30 seconds for the API's /healthz. " +
			"When another program listens on the address, it stops and says so. When a file cannot be written, the change to the socket fails, or Ctrl-C or a closed terminal ends it, it puts the units from before back and starts inbaid again if it ran. " +
			"A user name or path with whitespace, %, $, quotes, or a backslash is refused. " +
			"When the user is not root, each privileged step runs through sudo and may prompt. " +
			"Run it as the user that ran inbai init. It exits 1 when the service does not answer. --dry-run prints the files and commands and changes nothing.",
		Env:      []cli.EnvVar{configEnvVar},
		Examples: []string{"inbai service install", "inbai service install --dry-run", "inbai service install --inbaid /opt/inbai/bin/inbaid"},
		Run: func(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
			return serviceCmd("install", args, stdout, stderr, getenv)
		},
	},
	{
		Name:        "service status",
		Summary:     "Show whether the inbaid service is active and answering",
		Usage:       []string{"inbai service status [--config path] [--json]"},
		Description: "status asks systemctl whether inbaid is active and enabled and whether inbaid.socket is active and holds the address of the stored API URL, and calls /healthz there. It does not call /healthz when only the socket is active, because that would start inbaid. It exits 1 unless both are active and inbaid answers.",
		Examples:    []string{"inbai service status"},
		Run: func(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
			return serviceCmd("status", args, stdout, stderr, getenv)
		},
	},
	{
		Name:        "service uninstall",
		Summary:     "Stop, disable, and remove the inbaid systemd service",
		Usage:       []string{"inbai service uninstall [--dry-run] [--json]"},
		Description: "uninstall stops and disables inbaid.socket and inbaid, removes the units and the drop-ins that service install wrote, and reloads systemd. It does not touch config.json or the containers.",
		Examples:    []string{"inbai service uninstall"},
		Run: func(args []string, stdout, stderr io.Writer, _ func(string) string) int {
			return serviceCmd("uninstall", args, stdout, stderr, nil)
		},
	},
	{
		Name:    "inbox",
		Summary: "Create, list, and configure inboxes",
	},
	{
		Name:    "inbox create",
		Summary: "Create one inbox address",
		Usage:   []string{"inbai inbox create [--domain name] [--quota-bytes n] <local-part>"},
		Description: "The address is <local-part>@<domain> for the config domain, or for the domain --domain names. " +
			"That domain must be one inbai domain add added. The address and its account id are " +
			"written into the config file, which the message commands read.",
		Examples:   []string{"inbai inbox create alice", "inbai inbox create --quota-bytes 52428800 bob", "inbai inbox create --domain example.org hello"},
		Positional: true,
		Run:        inboxCreate,
	},
	{
		Name:        "inbox list",
		Summary:     "List inboxes and their account ids",
		Usage:       []string{"inbai inbox list [--limit n] [--cursor token] [--config path] [--json]"},
		Description: "Each line is an address and its account id, the <inbox-id> other commands take. A line that starts with next is the cursor for the next page.",
		Examples:    []string{"inbai inbox list", "inbai inbox list --limit 50 --cursor <token>"},
		Run:         inboxList,
	},
	{
		Name:        "inbox delete",
		Summary:     "Delete an inbox",
		Usage:       []string{"inbai inbox delete <address|local-part>"},
		Description: "The command deletes that account and removes the address from the config file. It does not ask first. It finds the inbox as the message commands do, but takes no inbox id: see inbai help message.",
		Examples:    []string{"inbai inbox delete alice@example.com"},
		Positional:  true,
		Run:         inboxDelete,
	},
	{
		Name:        "inbox generate",
		Summary:     "Create many numbered inboxes",
		Usage:       []string{"inbai inbox generate --count <n> [--prefix <text>] [--domain name]"},
		Description: "Addresses are <prefix>00000@<domain> and up, in the config domain or in the domain --domain names. A large request runs as a job, and the command prints its progress. Addresses that already exist are skipped.",
		Examples:    []string{"inbai inbox generate --count 10", "inbai inbox generate --count 100 --prefix test"},
		Run:         inboxGenerate,
	},
	{
		Name:        "inbox allowlist",
		Summary:     "Get, set, or clear an inbox's sender allowlist",
		Description: "An entry is one address or one domain, and a list holds at most 100. The list does not stop mail from arriving: a message read reports whether the sender matched.",
	},
	{
		Name:       "inbox allowlist get",
		Summary:    "Print an inbox's sender allowlist",
		Usage:      []string{"inbai inbox allowlist get [--config path] [--json] <inbox-id>"},
		Examples:   []string{"inbai inbox allowlist get <inbox-id>"},
		Positional: true,
		Run:        inboxAllowlistGet,
	},
	{
		Name:       "inbox allowlist set",
		Summary:    "Replace an inbox's sender allowlist",
		Usage:      []string{"inbai inbox allowlist set [--config path] [--json] <inbox-id> <sender> [<sender>...]"},
		Examples:   []string{"inbai inbox allowlist set <inbox-id> ada@example.com example.org"},
		Positional: true,
		Run:        inboxAllowlistSet,
	},
	{
		Name:       "inbox allowlist clear",
		Summary:    "Remove an inbox's sender allowlist",
		Usage:      []string{"inbai inbox allowlist clear [--config path] [--json] <inbox-id>"},
		Examples:   []string{"inbai inbox allowlist clear <inbox-id>"},
		Positional: true,
		Run:        inboxAllowlistClear,
	},
	{
		Name:        "inbox quota",
		Summary:     "Get or set an inbox's storage quota",
		Description: "<inbox-id> may also be an address in the config file, or a bare local part for the config domain. New inboxes get the server default, 100 MiB unless inbaid sets INBAI_STORAGE_QUOTA_BYTES.",
	},
	{
		Name:       "inbox quota get",
		Summary:    "Print an inbox's storage quota and usage",
		Usage:      []string{"inbai inbox quota get [--config path] [--json] <inbox-id>"},
		Examples:   []string{"inbai inbox quota get alice@example.com"},
		Positional: true,
		Run:        inboxQuotaGet,
	},
	{
		Name:        "inbox quota set",
		Summary:     "Set an inbox's storage quota in bytes, or unlimited for none",
		Usage:       []string{"inbai inbox quota set [--config path] [--json] <inbox-id> <limit-bytes|unlimited>"},
		Description: "<limit-bytes> is 1 or more. unlimited removes the cap. 0 is refused, because the mail server cannot hold a cap of 0 bytes.",
		Examples:    []string{"inbai inbox quota set alice@example.com 52428800", "inbai inbox quota set alice@example.com unlimited"},
		Positional:  true,
		Run:         inboxQuotaSet,
	},
	{
		Name:    "message",
		Summary: "Send and read mail as an inbox",
		Description: "A bare local part such as alice stands for alice@ and the config domain, the way inbox create reads it. " +
			"The commands look the address up in the inboxes map of the config file, which inbox create and inbox generate fill. " +
			"When it is not there, they ask the server. The commands list, get and attachment then also take an inbox id from inbox list.",
	},
	{
		Name:     "message send",
		Summary:  "Send a plain-text message",
		Usage:    []string{"inbai message send --from <address|local-part> --to <address> --subject <text> [--body <text>] [--attach <file>]"},
		Examples: []string{"inbai message send --from alice@example.com --to bob@example.net --subject hello --body 'Hi Bob'"},
		Run:      messageSend,
	},
	{
		Name:        "message list",
		Summary:     "List or search an inbox's messages",
		Usage:       []string{"inbai message list [--query text] <address|local-part>"},
		Description: "Each line is a subject and a preview. A subject or a preview with a tab, a line break or another character that does not print is printed in quotes, with that character as an escape such as \\t. A line that starts with next and a space is the cursor for the next page, and a subject that starts with the word next is in quotes. Scripts should use --json.",
		Examples:    []string{"inbai message list alice@example.com", "inbai message list --query invoice --limit 20 alice@example.com"},
		Positional:  true,
		Run:         messageList,
	},
	{
		Name:        "message get",
		Summary:     "Print one message and its attachments",
		Usage:       []string{"inbai message get <address|local-part> <message-id>"},
		Description: "Each attachment line is a blob id and a file name. Pass the blob id to message attachment. An attachment without a blob id has - in its place. A subject or a file name with a tab, a line break or another character that does not print is printed in quotes, with that character as an escape such as \\t. The text is printed as it is, so a line of it can look like any other line. Scripts should use --json.",
		Examples:    []string{"inbai message get alice@example.com <message-id>", "inbai message get --json alice@example.com <message-id>"},
		Positional:  true,
		Run:         messageGet,
	},
	{
		Name:        "message reply",
		Summary:     "Reply to a message",
		Usage:       []string{"inbai message reply --to <address> [--subject <text>] [--body <text>] <address|local-part> <message-id>"},
		Description: "Without --subject, the reply gets the original subject. An agent without read on the inbox must give --subject when --to is not the original sender.",
		Examples:    []string{"inbai message reply --to bob@example.net --body 'Thanks' alice@example.com <message-id>"},
		Positional:  true,
		Run:         messageReply,
	},
	{
		Name:       "message delete",
		Summary:    "Delete a message",
		Usage:      []string{"inbai message delete <address|local-part> <message-id>"},
		Examples:   []string{"inbai message delete alice@example.com <message-id>"},
		Positional: true,
		Run:        messageDelete,
	},
	{
		Name:       "message attachment",
		Summary:    "Save an attachment to a file",
		Usage:      []string{"inbai message attachment --output <file> <address|local-part> <message-id> <blob-id>"},
		Examples:   []string{"inbai message attachment --output note.txt alice@example.com <message-id> <blob-id>"},
		Positional: true,
		Run:        messageAttachment,
	},
	{
		Name:    "agent",
		Summary: "Create agents and manage their permissions",
		Description: "The permissions on an inbox are read, send, reply, delete, manage, and owner. " +
			"inbox:create on inbox * lets an agent create inboxes it owns, up to its limit. " +
			"inbox:provision on inbox * lets an agent create inboxes and bulk generate them, with no grant on them.",
	},
	{
		Name:    "agent create",
		Summary: "Create an agent and print its secret once",
		Usage:   []string{"inbai agent create <name>"},
		Description: "A name is 1 to 64 of a-z, 0-9, '.', '-', and '_', and starts and ends with a letter or digit. " +
			"The names operator and anonymous, and names that start with agent-, are refused: the audit log uses operator and anonymous, and agent- is the prefix of the ids the server gives agents that register.",
		Examples:   []string{"inbai agent create ada", "inbai agent create --json ada"},
		Positional: true,
		Run:        agentCreate,
	},
	{
		Name:    "agent list",
		Summary: "List agents, their labels, state, and inboxes owned",
		Usage:   []string{"inbai agent list [--limit n] [--cursor token] [--config path] [--json]"},
		Description: "The list holds every agent a client credential, an agent key, a registration, or a sign-in connection names. " +
			"CREATED and LABEL are set for an agent that registered with the connect code. The label is text the agent chose; " +
			"a label with characters that do not print is shown quoted. A line that starts with next is the cursor for the next page. " +
			"The list needs PostgreSQL.",
		Examples: []string{"inbai agent list", "inbai agent list --json"},
		Run:      agentList,
	},
	{
		Name:        "agent grant",
		Summary:     "Grant an agent one permission on an inbox",
		Usage:       []string{"inbai agent grant <agent> <inbox> <permission>"},
		Description: "<permission> is read, send, reply, delete, manage, or owner on an inbox id, or inbox:create or inbox:provision on '*'.",
		Examples:    []string{"inbai agent grant ada <inbox-id> read", "inbai agent grant ada '*' inbox:create", "inbai agent grant ada '*' inbox:provision"},
		Positional:  true,
		Run:         agentGrant,
	},
	{
		Name:       "agent revoke",
		Summary:    "Revoke one permission from an agent",
		Usage:      []string{"inbai agent revoke <agent> <inbox> <permission>"},
		Examples:   []string{"inbai agent revoke ada <inbox-id> read"},
		Positional: true,
		Run:        agentRevoke,
	},
	{
		Name:       "agent suspend",
		Summary:    "Stop an agent from getting or using tokens and keys",
		Usage:      []string{"inbai agent suspend <name>"},
		Examples:   []string{"inbai agent suspend ada"},
		Positional: true,
		Run:        agentSuspend,
	},
	{
		Name:       "agent resume",
		Summary:    "Let a suspended agent get and use tokens and keys again",
		Usage:      []string{"inbai agent resume <name>"},
		Examples:   []string{"inbai agent resume ada"},
		Positional: true,
		Run:        agentResume,
	},
	{
		Name:    "agent delete",
		Summary: "Delete an agent and everything inbAI keeps for it",
		Usage:   []string{"inbai agent delete <name>"},
		Description: "Removes the agent's client credentials, keys, registration, connections, reconnect codes, grants, and webhooks. " +
			"Its tokens stop working on their next call. Audit rows stay. An agent that owns an inbox is not deleted: " +
			"the command names those inboxes, and you delete them first.",
		Examples:   []string{"inbai agent delete ada"},
		Positional: true,
		Run:        agentDelete,
	},
	{
		Name:    "agent reconnect",
		Summary: "Print a code that adds a key or connection to an agent",
		Usage:   []string{"inbai agent reconnect [--config path] [--json] <agent>"},
		Description: "Entered where the connect code goes, at POST /v1/register or on the sign-in page, the code gives this agent " +
			"a new agent key or a new connection, with its inboxes, and creates no agent. It works once, for 15 minutes. " +
			"A new code for the agent replaces an unused earlier one. It works while registration is off and at the agent limit. " +
			"A suspended agent gets no code. The agent's other keys and connections keep working.",
		Examples:   []string{"inbai agent reconnect agent-7k2m9x4q1d8f"},
		Positional: true,
		Run:        agentReconnect,
	},
	{
		Name:    "agent key",
		Summary: "Issue, list, and revoke an agent's keys",
		Description: "An agent key is one fixed bearer token that names an agent, for a client that cannot exchange a secret. " +
			"It starts with inbai_ak_, does not expire, and works until it is revoked or its agent is suspended. " +
			"It carries the agent's grants and never the operator's. An agent holds at most 10 keys that are not revoked. " +
			"Keys need PostgreSQL.",
	},
	{
		Name:    "agent key create",
		Summary: "Issue a key for an agent and print it once",
		Usage:   []string{"inbai agent key create [--label text] [--config path] [--json] <agent>"},
		Description: "The server keeps only a hash of the key. The agent need not exist yet: a key alone makes an agent, " +
			"with no grants until agent grant adds them. The name follows the agent create rule: 1 to 64 of a-z, 0-9, '.', '-', and '_'. " +
			"An agent with an older name outside the rule gets no new key.",
		Examples:   []string{"inbai agent key create ada", "inbai agent key create --label 'hosted client' ada"},
		Positional: true,
		Run:        agentKeyCreate,
	},
	{
		Name:       "agent key list",
		Summary:    "List an agent's keys without the keys themselves",
		Usage:      []string{"inbai agent key list [--config path] [--json] <agent>"},
		Examples:   []string{"inbai agent key list ada"},
		Positional: true,
		Run:        agentKeyList,
	},
	{
		Name:        "agent key revoke",
		Summary:     "Revoke a key by its id",
		Usage:       []string{"inbai agent key revoke [--config path] [--json] <key-id>"},
		Description: "The next request with the key is refused.",
		Examples:    []string{"inbai agent key revoke <key-id>"},
		Positional:  true,
		Run:         agentKeyRevoke,
	},
	{
		Name:    "agent credential",
		Summary: "Revoke one of an agent's client credentials",
		Description: "A client credential is the client id and secret agent create prints. " +
			"agent create with the name of an existing agent adds another credential for that agent, with the same grants.",
	},
	{
		Name:    "agent credential revoke",
		Summary: "Revoke a client credential by its client id",
		Usage:   []string{"inbai agent credential revoke [--config path] [--json] <client-id>"},
		Description: "The secret no longer gets a token, and a token issued for it is refused on its next request. " +
			"The agent, its grants, keys, inboxes, and other credentials stay. Revoking an agent's last credential is allowed.",
		Examples:   []string{"inbai agent credential revoke <client-id>"},
		Positional: true,
		Run:        agentCredentialRevoke,
	},
	{
		Name:    "connect-code",
		Summary: "Make, replace, and turn off the code agents register with",
		Description: "An agent that presents the connect code at POST /v1/register gets a new agent id, inbox:create on *, and an agent key. " +
			"The server stores only a hash of the code, so a code is shown once, by the command that makes it. " +
			"A wrong code is refused and counted; the audit log records at most one refused code a minute. " +
			"Registration needs PostgreSQL and the Stalwart mail backend.",
	},
	{
		Name:        "connect-code status",
		Summary:     "Print whether registration is on, the agent limit, and refused codes",
		Usage:       []string{"inbai connect-code status [--config path] [--json]"},
		Description: "The code itself is not stored and is not printed.",
		Examples:    []string{"inbai connect-code status"},
		Run: func(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
			return connectCodeCmd("status", args, stdout, stderr, getenv)
		},
	},
	{
		Name:    "connect-code rotate",
		Summary: "Make a new connect code and print it once",
		Usage:   []string{"inbai connect-code rotate [--config path] [--json]"},
		Description: "The earlier code stops working at once. Agents that registered with it keep working. " +
			"Registration stays on or off as it was.",
		Examples: []string{"inbai connect-code rotate"},
		Run: func(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
			return connectCodeCmd("rotate", args, stdout, stderr, getenv)
		},
	},
	{
		Name:        "connect-code off",
		Summary:     "Turn registration off",
		Usage:       []string{"inbai connect-code off [--config path] [--json]"},
		Description: "Every code is refused, the right one included. Agents that registered keep working.",
		Examples:    []string{"inbai connect-code off"},
		Run: func(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
			return connectCodeCmd("off", args, stdout, stderr, getenv)
		},
	},
	{
		Name:     "connect-code on",
		Summary:  "Turn registration on with the current code",
		Usage:    []string{"inbai connect-code on [--config path] [--json]"},
		Examples: []string{"inbai connect-code on"},
		Run: func(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
			return connectCodeCmd("on", args, stdout, stderr, getenv)
		},
	},
	{
		Name:        "connect-code limit",
		Summary:     "Set how many agents may register",
		Usage:       []string{"inbai connect-code limit [--config path] [--json] <n|unlimited>"},
		Description: "The default is 100. 0 lets no agent register, and unlimited is no limit. A limit below the number already registered stops new registrations and removes no agent.",
		Examples:    []string{"inbai connect-code limit 25", "inbai connect-code limit unlimited"},
		Positional:  true,
		Run: func(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
			return connectCodeCmd("limit", args, stdout, stderr, getenv)
		},
	},
	{
		Name:    "connection",
		Summary: "List and revoke the sign-ins of hosted MCP clients",
		Description: "A hosted MCP client signs in at /oauth/authorize with the connect code, which registers a new agent, " +
			"or with a code from agent reconnect, which signs in as an existing agent. The sign-in makes a connection, which ties that client to that agent. Revoking a connection stops the client's refresh " +
			"token and its access tokens; the agent and its inboxes stay. Suspending the agent also stops it. " +
			"Connections need PostgreSQL.",
	},
	{
		Name:    "connection list",
		Summary: "List connections, revoked ones included",
		Usage:   []string{"inbai connection list [--agent name] [--limit n] [--cursor token] [--config path] [--json]"},
		Description: "CLIENT is the host the sign-in page named for the client. LAST USED is the last code exchange or refresh. " +
			"A line that starts with next is the cursor for the next page.",
		Examples: []string{"inbai connection list", "inbai connection list --agent agent-7k2m9x4q1d8f"},
		Run:      connectionList,
	},
	{
		Name:        "connection revoke",
		Summary:     "Revoke a connection by its id",
		Usage:       []string{"inbai connection revoke [--config path] [--json] <connection-id>"},
		Description: "The client's next refresh and its next call on /mcp are refused. A revoked connection is listed for 30 days.",
		Examples:    []string{"inbai connection revoke <connection-id>"},
		Positional:  true,
		Run:         connectionRevoke,
	},
	{
		Name:    "login",
		Summary: "Check credentials and save them in the config file",
		Usage:   []string{"inbai login [--url url] [--client-id id] [--clear] [--config path] [--json]"},
		Description: "With --client-id (or INBAI_CLIENT_ID) and INBAI_CLIENT_SECRET, login checks and stores the client " +
			"credentials, which later commands use before operatorToken. Otherwise it checks and stores INBAI_OPERATOR_TOKEN " +
			"and removes stored client credentials. --clear removes the stored client credentials only.",
		Env: []cli.EnvVar{
			configEnvVar,
			{Name: "INBAI_OPERATOR_TOKEN", Text: "operator token to store"},
			{Name: "INBAI_CLIENT_ID", Text: "OAuth client id, instead of --client-id"},
			{Name: "INBAI_CLIENT_SECRET", Text: "OAuth client secret"},
		},
		Examples: []string{
			"INBAI_OPERATOR_TOKEN=... inbai login --url https://inbai.example.com",
			"INBAI_CLIENT_SECRET=... inbai login --client-id <client-id>",
			"inbai login --clear",
		},
		Run: loginCmd,
	},
	{
		Name:        "retention",
		Summary:     "Print or set how many days mail is kept",
		Usage:       []string{"inbai retention [--days n] [--inbox id] [--config path] [--json]"},
		Description: "--days takes up to 36500 days, and 0 keeps mail. With --inbox, only that inbox changes. inbaid deletes older mail about once an hour.",
		Examples:    []string{"inbai retention", "inbai retention --days 14", "inbai retention --inbox <inbox-id> --days 7"},
		Run:         retentionCmd,
	},
	{
		Name:     "retention run",
		Summary:  "Delete mail older than the retention period now",
		Usage:    []string{"inbai retention run [--config path] [--json]"},
		Examples: []string{"inbai retention run"},
		Run:      retentionRun,
	},
	{
		Name:    "backup",
		Summary: "Write the inbAI database to a file",
		Usage:   []string{"inbai backup --file path [--config path] [--json]", backupFullUsage},
		Description: "The file has no message bodies. Back up the Stalwart database and volume as well. " +
			"It gets mode 0600. A backup that fails leaves the old file as it was, unless no new file can be put in its place. " +
			"The inbAI database is INBAI_DATABASE_URL when it is set, else databaseUrl in the config file, which inbai init writes in Docker mode. " +
			"The address is never printed.\n\n" +
			"--full backs up an install that inbai init made in Docker mode, for example before an upgrade. " +
			"It stops inbaid and Stalwart, copies both databases, config.json, the stack folder and the programs to a new folder, and starts them again. " +
			"Mail waits in the meantime. A folder without backup.json is incomplete. --full uses databaseUrl in the config file and ignores INBAI_DATABASE_URL.",
		Env: []cli.EnvVar{
			configEnvVar,
			{Name: "INBAI_DATABASE_URL", Text: "inbAI PostgreSQL URL for --file; wins over databaseUrl in the config file"},
		},
		Examples: []string{"inbai backup --file inbai.json", "INBAI_DATABASE_URL=postgres://... inbai backup --file inbai.json", "inbai backup --full"},
		Run:      backupCmd,
	},
	{
		Name:    "restore",
		Summary: "Replace the inbAI database from a file",
		Usage:   []string{"inbai restore --file path [--config path] [--json]", restoreFullUsage},
		Description: "restore --file replaces the inbAI tables without asking. Stop inbaid first. " +
			"The inbAI database is INBAI_DATABASE_URL when it is set, else databaseUrl in the config file, which inbai init writes in Docker mode. " +
			"The address is never printed.\n\n" +
			"--full rolls back to a folder that inbai backup --full wrote. Run the inbai in that folder, so the old version does the work. " +
			"It stops inbaid, puts the programs back, runs inbai init with the stored settings, replaces the inbAI database and starts inbaid. " +
			"It asks first. What inbAI stored after the backup is lost. Mail stays, unless you pass --with-mail. " +
			"Without --config it uses the config path that backup.json names, also when INBAI_CONFIG is set.",
		Env: []cli.EnvVar{
			{Name: configEnv, Text: "with --file, config file when --config is not given"},
			{Name: "INBAI_DATABASE_URL", Text: "inbAI PostgreSQL URL for --file; wins over databaseUrl in the config file"},
		},
		Examples: []string{"inbai restore --file inbai.json", "INBAI_DATABASE_URL=postgres://... inbai restore --file inbai.json", "<folder>/bin/inbai restore --full <folder>"},
		Run:      restoreCmd,
	},
	{
		Name:        "audit",
		Summary:     "List agent, grant, and inbox changes",
		Usage:       []string{"inbai audit [--after n] [--limit n] [--config path] [--json]"},
		Description: "Each line is an id, an action, the actor, and the target. A line that starts with next is the id to pass to --after.",
		Examples:    []string{"inbai audit", "inbai audit --after 120 --limit 50"},
		Run:         auditCmd,
	},
	{
		Name:    "mcp",
		Summary: "Serve the Model Context Protocol",
	},
	{
		Name:    "mcp serve",
		Summary: "Speak MCP on stdin and stdout",
		Usage:   []string{"inbai mcp serve [--config path]"},
		Description: "The first credential that is set wins: INBAI_ACCESS_TOKEN, INBAI_CLIENT_ID with INBAI_CLIENT_SECRET, " +
			"INBAI_OPERATOR_TOKEN, client credentials in the config file, operatorToken in the config file. " +
			"A token from client credentials is renewed before it expires.",
		Env: []cli.EnvVar{
			configEnvVar,
			{Name: "INBAI_ACCESS_TOKEN", Text: "access token to use as is"},
			{Name: "INBAI_CLIENT_ID", Text: "OAuth client id"},
			{Name: "INBAI_CLIENT_SECRET", Text: "OAuth client secret"},
			{Name: "INBAI_OPERATOR_TOKEN", Text: "operator token"},
		},
		Examples: []string{"inbai mcp serve", "inbai mcp serve --config /etc/inbai/agent.json"},
		Run: func(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
			return mcpCmd(append([]string{"serve"}, args...), os.Stdin, stdout, stderr, getenv)
		},
	},
	{
		Name:     "version",
		Summary:  "Print the version",
		Usage:    []string{"inbai version"},
		Examples: []string{"inbai version"},
		NoFlags:  true,
		Run: func(_ []string, stdout, _ io.Writer, _ func(string) string) int {
			writef(stdout, "%s\n", version.String(version.CLI))
			return 0
		},
	},
}
