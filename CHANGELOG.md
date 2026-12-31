Status: current

# Changelog

Versions follow semantic versioning. What stays stable during beta is in [What beta promises](docs/contributing/releasing.md#what-beta-promises). A change that needs action from you has a bold **Upgrade:** line. The release process is in [releasing.md](docs/contributing/releasing.md).

## Unreleased

### Changed

- IMAP mode: a message id now carries the mailbox's UIDVALIDITY, as `<uidvalidity>.<uid>`. When the mailbox is recreated on the mail server, for example by a restore, ids from before are not found: read, reply and delete answer `404`, and a list or search cursor from before answers `400`. When the mail server does not name a UIDVALIDITY, list, search, read, reply and delete now fail, and the server log says why. **Upgrade:** message ids you saved, ids in events from before the upgrade, and list and search cursors in the old form stop working. List the inbox again to get the new ids. See [IMAP mode](examples/imap/README.md).

### Fixed

- IMAP mode: when two inboxes log in with the same address and the id of one is the name part of it, `inbai message list`, `message get` and `message attachment` now take that inbox. Before, the id and the address could each tell you to give the other.
- IMAP mode: the inbox list now shows an account with the domain it logs in with. Before, it showed the server's domain for every account, and sending or replying with that address failed for an account in another domain. Give the `inbai message` commands the full address of such an account.
- HTML mail: text that `position` puts wholly above the page, or before its left side, is now left out, also when its margin, a `transform` or a box in it puts it there, and `hiddenTextRemoved` is then set. Nobody can scroll to such text. How far a box starts before the left side is judged in a window of a computer, not of a phone. Text of which only a small part is on the page can be left out too.
- HTML mail: in a box that cuts off its text, inbAI now works out better where text stands at the right side, in a table column, beside a float, after wide spaces, in a typewriter font, and in a box that a `transform` draws larger. Text that does not fit is left out, and `hiddenTextRemoved` is then set. Text near the edge can be left out too when it is not certain where it ends.
- HTML mail: text inside an element that some browsers draw as a button or a frame, such as `<camera>`, is now left out, and `hiddenTextRemoved` is then set. Some mail apps show that text. When a message has such an element, all text in the boxes that cut off their text is left out too, because inbAI cannot know how much room the element takes up.
- HTML mail: in a box that cuts off its text, inbAI now counts more of the boxes that a style adds with `::before` or `::after`: the size that `flex` gives them, letters made larger with `font-size-adjust`, an indent, and a space around the marks of a quote. Form fields and a `<marquee>` in a table cell count with their width too. Text that these push out of the box is left out, and `hiddenTextRemoved` is then set.
- HTML mail: in a box that cuts off its text, inbAI now works out better how wide a canvas, a video, a drawing, a frame or an object is when the message gives only one of its sides, or none. Text that it pushes out of the box is left out, and `hiddenTextRemoved` is then set. How wide an object or a video is differs between browsers, so text beside one can be left out although a person sees it. The parts of a row in `display: -webkit-box` now count as standing beside each other.
- HTML mail: in a box that cuts off its text, inbAI now counts the size and the width that a style gives the signs before the parts of a list with `::marker`. Text that they push out of the box is left out, and `hiddenTextRemoved` is then set. For a sign with letters that a usual font does not have, it is not known how high its line is, so text below one can be left out although a person sees it.
- HTML mail: in a box that cuts off its text and has no width of its own, inbAI now works out the width from the boxes around it: for a plain box, a table cell, a float, a box that `position` places, and a part of a row, a column or a grid. Text that does not fit is left out, and `hiddenTextRemoved` is then set. The first word directly after a picture that is wider than the box can be left out too although a person sees it. So can text beside something with a margin or a width in percent, in a box that is as wide as its text.
- HTML mail: text in the middle or at the right side of a line that is wider than the box around it, in a row, a column or a grid, is now placed where a browser puts it. Text that the box cuts off is left out, and `hiddenTextRemoved` is then set.
- HTML mail: in a box that cuts off its text, inbAI now sees when an animation changes a size, a space or a place. It then does not know where the text is, so text that may be cut off because of it is left out, which can be text a person sees, and `hiddenTextRemoved` is then set.
- HTML mail: text that an animation in a style hides for good is now left out, and `hiddenTextRemoved` is then set. Text that fades in and stays, pulses between two styles a person can see, or comes back when a short animation ends, is kept. Text that blinks without an end is left out too. Text with a style that depends on several rules which may not apply, such as three `@supports` rules, is now kept more often. An `opacity` now also counts for the background of an element, so text that is too pale against it is left out. See [What this does not cover](docs/agents/untrusted-mail.md#what-this-does-not-cover).
- HTML mail: in a box that cuts off its text, a label that a style takes from an attribute with a plain `attr(name)`, as in many tables that stack on a phone, is now counted as one written in the style. The cells after such labels were left out before.
- HTML mail: in a box that cuts off its text, more of the room that a style adds with `::before` or `::after` is now counted: borders, `letter-spacing`, `word-spacing`, a `line-height` without a unit, `zoom`, a `vertical-align` with a length, a margin below 0, the rows of a grid, and marks of a quote that are long. Text that these push out of the box is left out, and `hiddenTextRemoved` is then set. A `::before` that holds only a space and stands on a line of its own no longer counts as a line, so the text after it is kept.
- HTML mail: text that a style turns around a point far outside it, so that it ends up off the page, is now left out, also when an animation does it, and `hiddenTextRemoved` is then set. Text that turns around its middle, a corner or another point in it is kept.
- HTML mail: text with no opacity under the older name `-webkit-opacity` is now left out, and `hiddenTextRemoved` is then set. It is left out when a person does not see it with a mail app that reads that name, or with one that reads only `opacity`.
- HTML mail: text in a box that a style puts on a path with `offset` or `offset-path` is now left out, and `hiddenTextRemoved` is then set, because inbAI does not work out where on the path the box is drawn. This can be text a person sees.
- HTML mail: text outside the part of a box that `clip-path` or `clip` shows is left out, and `hiddenTextRemoved` is then set. inbAI works out where the sides of the shape are, such as those of an `inset()`, a `circle()` or a `polygon()`, and whether a word stands in an empty corner of a round or slanted shape. A shape on a link or other text in a line shows only the first line of it, as in a browser. A shape that inbAI does not work out, such as a `path()`, counts as showing nothing. A shape that an animation leaves on the text counts too, and one that it takes away again does not. Text in a table cell that `position` takes out of its row is left out when it is cut off at its place behind the other cells. `overflow-block: hidden` and `overflow-inline: hidden` count in the same way as `overflow-y: hidden` and `overflow-x: hidden`. A card with round corners, a button or a table with a slightly trimmed edge, and a section with slanted sides keep their text. Where the shape takes 100 pixels or more off the width or height of a box, the text inside it is kept and `hiddenTextRemoved` is set all the same.

## v0.1.0-beta.9 (2026-12-27)

Beta release. Changes since `v0.1.0-beta.8`. No upgrade steps.

### Changed

- `inbai init` now also stops before it changes anything in these cases: a first init that stopped halfway is run again after the same Compose project was started from another folder, and a public or external init finds an `inbaid` service whose unit does not set `INBAI_CONFIG` to a plain path. When an init in the folder of a removed install fails, the next one now asks for `--new-install`. See [When init does not find the config](docs/guides/cli.md#when-init-does-not-find-the-config).
- `inbai init` in Docker mode now stops when another program holds the recovery port, before it starts Stalwart, and signs in there only when Docker says that the stack's own Stalwart runs with that port. On a rerun it stops Stalwart for this check, and starts it again when the port is not free. It says which port and names `--recovery-port`. It also says so in one line when the certificate of Stalwart is not the one of the last init. See [Troubleshooting](docs/guides/troubleshooting.md#init-says-the-recovery-port-is-not-free).

### Fixed

- The `inbai message` commands and `inbai inbox delete` now also work for an inbox that the config file does not list, such as one kept after `inbai init --new-install`, or one that an agent or another machine created. They ask the server for it. `inbai message list`, `get` and `attachment` also take its id from `inbai inbox list`. Before, they stopped and said to create the inbox, which failed because it was already there. When the word or address you give fits two inboxes, they stop and use neither. See [Which address you can use](docs/guides/cli.md#which-address-you-can-use).
- IMAP mode: when the mailbox is recreated on the mail server during a clean-up of old mail, for example by a restore, the clean-up of that inbox now stops with an error and the next one lists the mail again. Before, it could delete a newer message that had got the number of an old one.
- HTML mail: inbAI now reads the numbers and sizes in a style as a browser does: when values stand without a space between them, such as `0-5px`, when a number is very large, and when a size is `-0`. A value that a browser refuses, such as `gap: -5px` or `color: rgb(0 0 0 1)`, is no longer used. A size in `-webkit-calc()`, which only some browsers read, counts as not known. A style that ends inside an open bracket or string is now used, and so is an address with an escape in it, as in a browser. Text in an element with `display: table-column`, which a browser does not draw, is left out, and `hiddenTextRemoved` is then set.
- HTML mail: in a box that cuts off its text and has no height of its own, inbAI now works out where the box ends, and leaves out text that `position` puts below that end, because a person does not see it. `hiddenTextRemoved` is then set. A badge, or a caption on a picture, that is inside the box is kept, also when the picture has no height in the message. When inbAI cannot work out the height, for example with columns, or a grid with several rows, placed text low in such a box can be left out although a person sees it.

## v0.1.0-beta.8 (2026-12-27)

Beta release. Changes since `v0.1.0-beta.7`. Read the **Upgrade** lines under Changed before upgrading.

### Added

- MCP: `send_message` and `reply_message` take an optional `idempotencyKey`, over HTTP and over stdio. When a call times out, repeat it with the same key and the same content, and the message is not sent twice. Before, a repeat always sent a second message. An older `inbaid` or `inbai mcp serve` refuses the argument as unknown. See [Repeat a send](docs/agents/mcp.md#repeat-a-send).

### Changed

- `inbaid` is about 2.4 MB smaller, 14 % on Linux. The sign-in page looks and works as before.
- `inbai` and `inbaid` now read the environment variable `INBAI_CONFIG` when `--config` is not given, and say on stderr which file that is. **Upgrade:** if you have the variable set, it was ignored before and is now used, also by commands that write or delete. Unset it to keep the default file. See [Config directory](docs/guides/install.md#config-directory).
- `inbaid` and `inbai` now check that they talk to the mail server that `inbai init` set up. `init` installs a certificate in Stalwart for this and saves `stalwartCertSha256` in `config.json`. **Upgrade:** `inbai upgrade` does it for you. If you upgrade another way, run `inbai init` again with the same domain and flags and restart `inbaid`; until then mail works as before and `inbai doctor` shows a warning. See [Troubleshooting](docs/guides/troubleshooting.md#this-is-not-the-mail-server-that-inbai-init-set-up).
- `inbai init` now stops before it changes anything when the stack folder belongs to a finished install and its config is not found. It says so and asks for `--config` or `INBAI_CONFIG`. Before, it set up a new install in the same Stalwart and replaced the API key and the operator password of the one that ran. It also stops when the stack folder is empty but Docker already has data of the same Compose project, and when it cannot ask Docker. With `--url` or `--no-docker`, and with `--public` unless you give `--no-service`, it stops when the inbaid service uses another config file. **Upgrade:** a script that means to start over without the config needs the new flag `--new-install`. The new config keeps mail for 30 days, so read first how to keep older mail. See [When init does not find the config](docs/guides/cli.md#when-init-does-not-find-the-config).
- A command that changes `config.json`, and `inbai service install`, now stops when root runs it, for example with `sudo`, and the config belongs to another user. It says who to run it as, and changes nothing. Before, the new file belonged to root and `inbaid` could not read it. **Upgrade:** run `inbai upgrade` as the user the config belongs to, without `sudo`. With `sudo`, the `inbai upgrade` of an older version stops after it has replaced the programs; then run `inbai init` as that user and restart `inbaid`. Change scripts that run one of these commands with `sudo` in the same way. See [troubleshooting](docs/guides/troubleshooting.md#a-command-says-the-config-belongs-to-another-user).
- The Compose stacks now report PostgreSQL as healthy only when it answers over the network. On a first start they did so before, while it was still being set up and the `inbai` database did not exist. A hand-run stack in `deploy/compose` needs the new `compose.yaml`.
- The longest retention period is now 36500 days, about 100 years. `inbai retention --days` and `PUT /v1/retention` refuse a larger number and change nothing, and `inbaid` does not start with one in `INBAI_EVENT_RETENTION_DAYS`, `INBAI_DELIVERY_RETENTION_DAYS`, or, in IMAP mode, `INBAI_RETENTION_DAYS`. A larger period that is already stored, or is in the config file, counts as 36500 days. Before, an extremely large number could make new mail count as old. **Upgrade:** if one of the three variables is above 36500, set it to `0` to keep everything, or to at most 36500.

### Fixed

- The Compose stack in `deploy/compose` now builds `inbaid` without debug data, as the releases do. The program in the image is about 7.6 MB smaller, 30 %. To get it, update your clone of this repository and run `docker compose up -d --build`.
- A long HTML message with many `<` signs that start no tag, such as pasted program code, keeps its text. Before, `text` could come with nothing from the HTML and `hiddenTextRemoved` set.
- An HTML message with hundreds of words in angle brackets, such as `<name>`, `List<String>` or `<name@example.com>`, keeps its text. Before, `text` could come with nothing from the HTML and `hiddenTextRemoved` set. That can still happen when such a word is an element of HTML, as in `List<Object>`.
- On a host with the systemd service, a command that uses another config file and an `http` address that systemd does not hold still sends nothing there, but it no longer tells you to reinstall or uninstall the service, unless you changed the `apiUrl` of the service. It says how to use another `inbaid`, and when the socket of the service is not active it names `inbai service status`. See [Run inbaid as a service](docs/guides/install.md#run-inbaid-as-a-service).
- HTML mail: text beside a picture in a row now stays whole in most cards that cut off what is too wide. inbAI now gives such a text the room that is left beside the picture, as a browser does, in a flex row and in a table with one row. Before, it took the text to be as wide as the card, and words at the end of each line were missing. When inbAI cannot work out the room, for example with `min-width`, a very long word or a table with several rows, it reads the text as before. In a card with a fixed height, the text now takes more lines, so words near the bottom edge that were kept before can be left out.
- HTML mail: inbAI now reads the `right` and `bottom` of a placed box in the direction they move it, also in right to left text and when `left` or `top` is set too. Text that they move far out of view, up or to the left, is left out with `hiddenTextRemoved` set. Text that a value below 0 moves down or to the right, such as a badge beside its box, is kept.
- HTML mail: inbAI is more careful with text beside a floating image or box, in a box that cuts off its text. Text that may be cut off is left out, and `hiddenTextRemoved` is then set.
- HTML mail: inbAI now ends each rule and each declaration of a style where a browser does, so the text it keeps is closer to what a person sees. When a message has several style sheets in `data:` addresses, or `<style>` elements with different titles, a mail app may use only some of them. inbAI then leaves out text that may be hidden, which can be text a person sees, and sets `hiddenTextRemoved`. See [What this does not cover](docs/agents/untrusted-mail.md#what-this-does-not-cover).
- HTML mail: a card with a fixed height that cuts off its text now keeps the words a person sees, with or without a picture floating beside the text. inbAI now counts how wide the letters are in the fonts the style names: Arial, Helvetica, Helvetica Neue, Verdana, Tahoma, Trebuchet MS, Georgia, Times New Roman, Times, Courier New, Courier and Menlo, regular and bold, and Geneva, regular, for Latin, Greek and Cyrillic letters. Before, most of the text of a card with a picture could be missing. Words on the last lines can still be missing, and more of the text, also in a card without a picture that kept all its words before, when the style names another font, such as Segoe UI, Roboto or a web font, when the letters are slanted in Helvetica Neue, Verdana, Trebuchet MS, Georgia, Times New Roman or Times, of a weight between regular and bold in Helvetica Neue, or bold in Geneva, or when the text is in another alphabet. `hiddenTextRemoved` is then set. See [What this does not cover](docs/agents/untrusted-mail.md#what-this-does-not-cover).
- HTML mail: inbAI follows a placed box more closely to where a browser puts it. In a right to left page, text far to the left of its place is kept, and text far to the right, where the page cannot be scrolled, is left out. In a box that cuts off its text, inbAI leaves out text that `left`, `right` or `bottom` puts outside that box, and a margin counts too. `hiddenTextRemoved` is then set.
- HTML mail: inbAI now uses a style rule in the cases a browser does. This covers `@namespace`, selectors with many parts or a mistake in them, rules inside a rule, `@media` lines, the `type` of a `<style>` element and a policy for styles in the message. In a box that cuts off its text, inbAI now also follows a `transform` or `translate` in a size such as `10px`, a `white-space` with `var()` and the width `min-content`. When a browser and a mail app may differ, inbAI leaves out text that may be hidden, which can be text a person sees, and sets `hiddenTextRemoved`. See [What this does not cover](docs/agents/untrusted-mail.md#what-this-does-not-cover).
- HTML mail: in a box that cuts off its text, inbAI now counts borders, `aspect-ratio` and margins below 0. Text that may be cut off because of them is left out, and `hiddenTextRemoved` is then set. When `aspect-ratio` sets a height and the width is not known, the text after it in such a box is left out too, which can be text a person sees.
- HTML mail: inbAI now reads a message with a box that `left` or `right` moves both as a phone and as a wide window show it, and counts the move from where the box stands. Text that ends up past the left edge of the page, or outside a box that cuts off its text, is in most cases left out with `hiddenTextRemoved` set, also when the box is moved only a little or by a percentage. Text in a right column that is moved just as far, and is still on the page, is kept. Text that such a move takes out of view only on a phone is now left out too.
- On a local install where `inbaid` runs as the systemd service, `Do next` of `inbai init` and `inbai upgrade` no longer says to stop `inbaid` and run `inbaid serve`. `inbai init` says to run `sudo systemctl restart inbaid` when it did not restart the service itself. `next` in the `--json` output says the same. See [Run init again](docs/guides/cli.md#run-init-again).
- Two inbAI programs that start at the same moment on a new database, such as `inbaid` and `inbai init`, both work now. Before, one of them could stop with a `duplicate key` error, and a new start fixed it.
- IMAP mode: a refused login for sending is now remembered like one for reading. For 15 minutes after either, reads and sends of that account get the same error without a new login. When the password worked for the other one in the last 15 minutes, only the refused one is held back, so an account that may read but not send keeps its reads and events. When both are held back, the one that was not refused is tried first, and the refused one can wait up to 30 minutes. A send that is held back does not count toward the send limits. Calls that come at the same moment no longer each try a refused password. The error in the server log now names the account. See [IMAP and SMTP](examples/imap/README.md#transport-security).
- `inbai backup --full` and `inbai restore --full` now stop before they change anything when they cannot see which config file the inbaid service uses. Before, they went on, and the service could start in the middle of the work. `inbai upgrade` makes the same backup first, so it stops there too, before it replaces anything. Run them as the user that the config belongs to.
- IMAP mode: the hourly deletion of old mail now asks the mail server only for the old mail and begins with the oldest. Before, it read the list of an inbox from the newest message down, so in a very large inbox its 10 minutes could end before it reached any old mail. A message that the server fails on no longer holds back the rest: the run goes on, or the next one begins after it. Deleting a message with an id that is not written as inbAI gives it now returns `404` in IMAP mode. See [Retention](docs/guides/cli.md#retention).

## v0.1.0-beta.7 (2026-12-25)

Beta release. Changes since `v0.1.0-beta.6`. Read the **Upgrade** lines under Changed before upgrading.

### Known issues

- HTML mail: when a picture floats beside the text in a box that has a `height` or a `max-height` and cuts off what does not fit, such as a card, most of the visible text in that box can be missing. This can also happen when the box is twice as high as its text needs. `hiddenTextRemoved` is then set. A later release fixes this.

### Changed

- When `inbai init` runs again on the same install, as it does in `inbai upgrade`, `Do next` no longer lists the steps of a first install. A public host is told to run `inbai doctor`, and a local install to start `inbaid` again. On a public host, a changed mail host or API host name still gives the full list, and so does the first `--public`.
- The Compose stacks name exact versions of PostgreSQL (`postgres:16.16-alpine`) and Caddy (`caddy:2.11.9`), as they do for Stalwart. An existing install moves to them with `inbai upgrade`, or with the `inbai init` after the install script, and keeps its data. Before, a server kept the PostgreSQL and Caddy of the day it was installed. A hand-run stack in `deploy/compose` gets them with the new `compose.yaml`. See [Upgrade Stalwart](docs/guides/public-host.md#upgrade-stalwart).
- The systemd service shows `inbaid` only the files it needs: the home folders look empty except for its config, and it cannot open the Docker socket or any other Unix socket. The unit is applied by `inbai init --public`, `inbai upgrade` on a public host, and `inbai service install`. **Upgrade:** if you install the unit by hand, or your own override names a file in a home folder (such as `INBAI_IMAP_ACCOUNTS`) or a database on a Unix socket, add the lines in [Run inbaid as a service](docs/guides/install.md#run-inbaid-as-a-service). If the address of your own PostgreSQL names a file in a home folder with a space in its path, such as a certificate, `inbai service install` now stops and says so. Rename the file first.
- The Compose stack in `deploy/compose` runs `inbaid` as a user without root rights. `config.json` on the host keeps its owner and mode. To get it, take the new `compose.yaml` and run `docker compose up -d --build`.
- An `Idempotency-Key` left by a request that never finished is freed after 15 minutes. It was 10. A slow send over SMTP that still runs then is not repeated.
- When the mail server gives no clear answer to a send or reply, for example because the connection broke, the error now says that the message may have gone out, and its `Idempotency-Key` stays in use. A retry with that key is `409` and sends nothing. The same goes for a message that was handed to the mail server and has no stored result after 15 minutes, for example because `inbaid` stopped. Before, a retry could send the message twice. When the database fails before the message is handed over, nothing is sent. When it fails after the message went out, the answer is now success. See [Idempotency keys](docs/agents/rest.md#idempotency-keys).
- `to` on a send or reply must be one plain address such as `bob@example.com`. White space inside it, an invisible character before the `@`, angle brackets, a second address, an empty part, or an IP address without square brackets is now `400`. Before, most of these ended as an error from the mail server. The suppression list and the send limits now see every spelling of a domain as one: a dot at the end is dropped, and an international domain is sent in its ASCII form (`xn--`). See [Send and reply](docs/agents/rest.md#send-and-reply).
- An agent may have 10 open calls that wait for an event, `GET /v1/events` and `wait_for_message` together. The next one is `429` until one ends. The operator is not limited. A waiting call now asks the database twice a second, not 50 times, so new mail reaches it up to half a second later than before. The `read` grant is checked again right before events are returned. See [Feed](docs/agents/events.md#feed).
- MCP: an argument of the wrong type now returns an error that names it, such as `to must be a string`, and the tool does nothing. An optional argument of the wrong type was treated as left out. An argument that is `null` still counts as left out. See [Results and errors](docs/agents/mcp.md#results-and-errors).
- `tools/load` has no `-token` flag any more. It reads the operator token only from `INBAI_OPERATOR_TOKEN`.
- An agent may have 5 bulk creates waiting or running. One more is answered with `429`. An operator has no such limit. See [Generate inboxes in bulk](docs/agents/rest.md#generate-inboxes-in-bulk).
- With a database, an idempotency key is now kept for 7 days after its first use, and the result of a bulk job for 30 days after the job was started. Before, both were kept for ever. Audit rows are still never deleted. See [Prune](docs/guides/scaling.md#prune).
- The webhooks of one agent now use at most a quarter of `INBAI_WEBHOOK_WORKERS` at once, 4 with the default, and the delivery that has been due longest goes first. An agent whose receivers do not answer no longer holds up the webhooks of other agents. Choosing the next delivery is fast also when many are waiting. If one agent has many busy webhooks, raise the setting. See [Webhook workers](docs/guides/scaling.md#webhook-workers).
- With the systemd service, systemd holds the port of `inbaid`, also while `inbaid` restarts. A second unit, `inbaid.socket`, does this. `inbai init`, which `inbai upgrade` runs, and `inbai service install` add it to a service that you have. If another program listens on the address, `inbai service install` stops and says so. A command that finds the service without its socket on the address does not send a token or a client secret there. `inbaid` waits before it opens the database while a backup, a restore, or an upgrade works, and says so in its log. An address with `localhost` is now `127.0.0.1` for `inbaid`, the CLI, and Caddy. **Upgrade:** if you wrote the unit by hand, or your own override has an empty `BindReadOnlyPaths=` line, add the lines for `config.json.lock` in [By hand](docs/guides/install.md#by-hand). An `--addr` of your own must be the address of the socket. If you use `http://localhost` without a public URL, sign in again in MCP clients. To go back to `v0.1.0-beta.6` or older, first run `sudo systemctl disable --now inbaid.socket`. See [Run inbaid as a service](docs/guides/install.md#run-inbaid-as-a-service).

### Fixed

- IMAP mode: a request that is cancelled or runs out of time now ends its connection to the IMAP or SMTP server. It kept waiting for as long as the server held the connection open. A mail server that is silent for 60 seconds ends the call with an error in the server log. After a whole message is sent, `inbaid` waits up to 10 minutes for the SMTP server's reply, also when the request is cancelled, so that a sent message is not reported as failed. See [IMAP and SMTP](examples/imap/README.md#transport-security).
- IMAP mode: a message read now has `subject`, `messageId`, `inReplyTo`, `references`, and the right `receivedAt`. Before, a reply had the subject `Re: ` and no `In-Reply-To` or `References`, so mail apps did not show it in its thread. `hiddenTextRemoved` on a message read now covers `subject` too. See [IMAP mode](docs/agents/untrusted-mail.md#imap-mode).
- IMAP mode: a sent `subject` that is not ASCII, or is too long for one line, is now encoded as mail standards require. A `subject` that was already encoded by the caller is now sent as literal text, so give `subject` as plain text. At most 50 ids are sent in `References`: the first and the last 49.
- A reply with no subject of its own no longer adds a second `Re:` when the original subject already starts with `Re:`, in any letter case. One effect on retries: if such a reply to a `Re:` message finished before the upgrade, and you repeat it afterwards with the same idempotency key and still no subject, it is refused as a reused key instead of answered as already sent.
- IMAP mode with `INBAI_DATABASE_URL`: the event feed, webhooks, and `wait_for_message` now report new mail for every account in the account file. Before, they never reported anything. Mail that arrives before the first successful check of an account, normally within 30 seconds after the first start, gives no event. An account removed from the file is no longer checked after the next start.
- IMAP mode: when the mail server refuses an account's login, for example because of a wrong password, `inbaid` waits before it checks that account for new mail again: 5 minutes, then twice as long each time, up to 6 hours. The hourly deletion of old mail, if you turned it on, tries a refused login once an hour, not five times. Before, a wrong password could make the mail server ban `inbaid`, which cut off every account. After you correct the password, restart `inbaid`.
- The hourly deletion of old mail goes on with the next inbox when one inbox fails, for example because of a wrong password in IMAP mode. Before, the inboxes after it kept their old mail. The log names each inbox that failed.
- A failed send no longer uses up the send limits when the message was not sent, also when the caller has disconnected or the day or minute changes during the send. A send without a clear answer from the mail server counts, because the message may be on its way. If inbAI cannot give a use back, it logs a warning.
- IMAP mode: when the header of an HTML part names no charset, inbAI now looks for one in the XML declaration and in each whole meta tag. Text and links outside those tags no longer count. A page that names an unknown charset, UTF-16, or two charsets that read its text in different ways gives no text, with `hiddenTextRemoved` set.
- IMAP mode: `hiddenTextRemoved` is now set in more cases where a mail app may show another subject than `subject`. See [IMAP mode](docs/agents/untrusted-mail.md#imap-mode).
- IMAP mode: a From or Reply-To field on more than one line is now read whole. Before, `from` could lack the address, and a reply was refused.
- `senderAllowed` is now true only when the message has one From field with one address, in Stalwart mode and in IMAP mode. Only A to Z have another case in an address: write any other letter in the list as the sender does. See [Sender allowlist](docs/agents/untrusted-mail.md#sender-allowlist).
- IMAP mode: a message with a very large header is now read quickly. Only the first 1 MiB of a header is read. A `subject` over 1000 characters is cut there, also in the subject of a reply, and `hiddenTextRemoved` is set.
- IMAP mode: an answer of the mail server that inbAI does not expect, or that is too large, now ends that call with an error in the server log. One line may have 16 MiB, and the whole answer to one command 80 MiB, so the largest allowed message still fits. In a list or a search, at most 64 KiB of a Subject field is read.
- IMAP mode: the text of a sent message now arrives as you gave it, also with long lines, spaces at the end of a line, and letters outside ASCII. An attachment keeps its name with quotes and letters outside ASCII. An attachment `type` that is not a content type is sent as `application/octet-stream`, and one with a wrong parameter is sent without parameters. `to` must be one address without a name: anything else is refused before the mail server is asked.
- IMAP mode: when the mail server refuses an account's login, reads of that account get the same error for 15 minutes without a new login. Before, each read tried again, which could make the mail server ban `inbaid`. After you correct the password, restart `inbaid`. See [IMAP and SMTP](examples/imap/README.md#transport-security).
- IMAP mode: all HTML parts of a message now share one limit for the work of reading them, as in Stalwart mode. Before, one step of the reading had a limit for each part.
- IMAP mode: more ordinary HTML mail that names no charset in its header, or has a damaged character, now gives its text. Letters such as å may stand in the description of a page, a table summary, the name of a link, a placeholder, and a comment in a style sheet, and a style that tests one attribute no longer matters for the others. See [IMAP mode](docs/agents/untrusted-mail.md#imap-mode).
- The programs in a release now say that they are built from the exact source of the release. Before, `go version -m` showed `vcs.modified=true` for all but the first one built, although nothing in the source was changed.
- `inbai backup --full` and `inbai upgrade` no longer start `inbaid` when Stalwart does not start after the copy. Both stay stopped, and the error says how to start them. See [Back up an install made by inbai init](docs/guides/backup.md#back-up-an-install-made-by-inbai-init).
- `inbaid` and `inbai` sign in to the PostgreSQL container that `inbai init` made only with the method that container uses (`scram-sha-256`). `inbai init`, which `inbai upgrade` runs, adds this to the stored `databaseUrl`. The address of a database of your own, in `INBAI_DATABASE_URL` or in an install made with `--url`, is not changed.
- A bounce with a long text in another language is now put on the suppression list. The reason is cut between two letters, and characters the database cannot store are left out. When one event of a call from the mail server cannot be stored, the others still are. See [Suppression](docs/agents/events.md#suppression).
- `POST /oauth/token` answers `503` with `temporarily_unavailable` when it cannot check a client id and secret, for example because the database is down, and the request log has the cause. It answered `401` with `invalid_client`, as for a wrong secret. `401` now means that the credential is refused.
- The answers of `POST /v1/agents` and `POST /v1/webhooks`, which show a secret once, now have `Cache-Control: no-store`, like every other answer with a secret.
- When `POST /v1/agents` makes a credential but cannot write its audit row, the request log now has the error.
- Stalwart mode: an inbox with many very long subjects can be listed and searched, and its old mail is deleted. A subject over 64 KiB is empty in lists and searches, with `hiddenTextRemoved` set.
- `inbai backup --file` and `inbai message attachment --output` now always write a file with mode `0600`. A file that was already there kept its old mode. When the write fails, the old file stays as it was. In a folder you may not write to, and for a file mounted by itself in a container, the old file is set to `0600` and written to. When `root` replaces a file, the file keeps its owner only in a folder of `root` that no one else can write to. See [Backup and restore](docs/guides/cli.md#backup-and-restore).
- `inbai message list` and `inbai message get` print a subject, a preview, or a file name on one line. One with a tab, a line break, or another character that does not print is printed in quotes, with that character as an escape such as `\n`. In a list, a subject that starts with the word `next` is in quotes too, because the line with the cursor starts with it. An attachment without a `blobId` is printed as `attachment - <name>`. In the text, every line ending is a line feed. `--json` has not changed, and scripts should use it.
- With a database, a bulk create that takes more than two minutes runs once and keeps its result. Before, a second run could start and end the job as failed with an empty list. A long bulk create no longer delays the hourly deletion of old mail and the hourly prune. See [Job queues](docs/architecture.md#job-queues).
- When the deletion of old mail fails or is stopped halfway through an inbox, the messages it already deleted there are now in the count and in the audit log.
- With a database, one run of the hourly deletion of old mail now ends after 10 minutes, as it already did without one. A run that reached the limit is not repeated before the next hour. The next run begins with the inbox where it stopped, or with the one after it when that inbox alone took the whole run, so one large inbox does not hold back the others. With Stalwart, inbAI now asks only for the old mail of an inbox. Before, a mail server that did not answer could hold back the check for new mail and the hourly prune for much longer.
- A bulk create that an agent started now stops before its next 200 inboxes when the agent is suspended, loses `inbox:provision`, or may no longer create inboxes in the domain. The job then ends as `failed` with the reason, and lists the inboxes it already created. Before, it went on to the end.
- A failed bulk job now lists the inboxes it created, as far as the mail server named them. Before, the list was empty and `created` was 0.
- The `error` of a failed bulk job now gives inbAI's own reason or why the mail server refused. For any other failure it is `internal error, see the server log for job <id>`, and the full text is in the server log under that id. This also holds for jobs that failed before the upgrade.
- A share, an unshare, an allowlist, or a storage quota call that changes nothing no longer writes an audit row.
- `inbai backup --file` now copies the inbAI database as it was at one moment, also when `inbaid` is running. Before, a write during the backup could make `inbai restore` refuse the file. Still stop `inbaid` and Stalwart first when you back up the whole server by hand, so that all copies match. See [Back up by hand](docs/guides/backup.md#back-up-by-hand).
- Reading an HTML message with a very long style value takes less time.
- HTML mail: in a box that cuts off its text, inbAI now leaves out text that stands after a height, a margin, a padding, or a width it cannot work out, such as one with `var()`. `hiddenTextRemoved` is then set. Before, it counted such a size as 0 and kept the text.
- HTML mail: in a box that cuts off its text, inbAI now reads a margin or a padding in percent at more window sizes, and leaves out text that such a space pushes out of the box in a wide window or in a narrow one. `hiddenTextRemoved` is then set. Before, it read only one size.
- HTML mail: a line height, a height, a width, or a padding that is worked out with math such as `calc()` and gives less than 0 now counts as 0, as in a browser. Before, inbAI could keep text in lines without a height, and leave out text that is shown.
- HTML mail: `calc()` with a percentage is now read for the real box around the text, when inbAI knows how wide that box is and where it stands. Before, text in a box placed with `left: calc(50% - 150px)` could be left out although a person sees it.
- HTML mail: text in a band that is as wide as the window, inside a narrower wrapper, is now kept. Before, inbAI left out such text when the band started more than 500 px to the left of its wrapper.
- HTML mail: in a box that cuts off its text, inbAI now also counts `padding-block` and `padding-inline`, and a `font-size` it cannot work out, when it works out where the text after them stands.
- HTML mail: in a box that cuts off its text, inbAI now counts the room of an element it does not read, such as a drawing, a video, or a frame, and leaves out text that this element pushes out of the box. `hiddenTextRemoved` is then set. The height of a drawing can come from its `viewBox`. Text below a video with a `src` and no height of its own is left out in such a box when the box has a height of its own or a greatest one, because the height of the video is not known. Before, inbAI counted such an element as if it had no height.
- HTML mail: in a box that cuts off its text, inbAI now keeps more of the text that stands beside a floating image, box, or table, and keeps text after a box that a browser counts as empty or as smaller than its content, such as one with `content-visibility: hidden`, `contain: size`, or a small `zoom`. It leaves out text that a floating box pushes out of the box. Before, it placed floating boxes one below the other, like other boxes. In a box with a `height` or a `max-height`, most of the text beside a floating image can still be missing, see Known issues.
- HTML mail: in a box that cuts off its text, inbAI now places the text of a table cell where a browser does: at the top, in the middle, or at the bottom of a row that is as high as its highest cell. It also follows an item that a style puts before the text, a table row that takes no room, and the height of an element whose rule may or may not apply, such as one in `@supports`, and leaves out text that can be out of the box. `hiddenTextRemoved` is then set.
- HTML mail: a message with one very long comment, such as one a word processor writes, or with many `>` characters in its text or its style, is now read in full in most cases, up to 1 MiB. Before, inbAI counted each `>` as the end of a tag and could reach its limit on work, so that `text` and `preview` had nothing from the HTML.
- HTML mail: inbAI now reads a style sheet that a `<link>` or an `@import` gives in a `data:` address, and keeps only text that is shown with and without it. When the HTML names a style sheet that inbAI cannot read, such as one in another part of the message, `hiddenTextRemoved` is set and the text is kept. A style sheet on a web server is still not read and does not set it. See [What this does not cover](docs/agents/untrusted-mail.md#what-this-does-not-cover).
- Stalwart mode: the messages on one page of a list or a search now share a limit on the work inbAI does to make their previews. A page of ordinary newsletters stays far below it. When a page reaches it, the HTML messages that are left have an empty `preview` with `hiddenTextRemoved` set, and the next calls go on with the rest. inbAI also stops making previews soon after the caller has disconnected. See [Hidden text](docs/agents/untrusted-mail.md#bodies-that-cannot-be-read-safely).

### Security

- HTML mail: inbAI now also leaves out text that is hidden only at a window size between the smallest and the largest one it reads, such as only on a laptop. The text can be cut off by a box, or be too small to read because its size follows the window. `hiddenTextRemoved` is then set. See [Hidden text](docs/agents/untrusted-mail.md#hidden-text).

## v0.1.0-beta.6 (2026-12-24)

Beta release. Changes since `v0.1.0-beta.5`. No upgrade steps.

### Fixed

- inbAI limits the memory and the work it uses to read the HTML of a message, in lists, searches, and single reads. Over the limit, `text` and `preview` have nothing from the HTML, and `hiddenTextRemoved` is set. See [Hidden text](docs/agents/untrusted-mail.md#hidden-text).

### Changed

- inbAI is built with Go 1.27.5. Building from source needs that version or later.

## v0.1.0-beta.5 (2026-12-24)

Beta release. Changes since `v0.1.0-beta.4`. No upgrade steps.

### Security

- HTML mail: `text` and `preview` now hold the visible text of the part a mail app shows, and characters that draw nothing are removed. Best effort. See [Hidden text](docs/agents/untrusted-mail.md#hidden-text).

### Added

- A message has `hiddenTextRemoved` set to true when something a person would not see was left out. It is in the REST API, in the MCP tools, and in `inbai message get`, which prints a note. Many newsletters hide a line of preview text, so the field is a notice, not an alarm.

### Changed

- `text` of an HTML message is its visible text, with each link written as `text (address)`. It was the HTML source for a message without a text part, and the text part for a message with both. A client that parsed HTML out of `text` gets plain text now. No upgrade steps.
- Text of an HTML message that is shown only on some screens, such as only on a phone or only in a dark theme, is left out of `text`, and `hiddenTextRemoved` is set. `[…]` stands for a table cell that was left out that way.
- `preview` is the first 256 characters of `text`, on one line. It was the preview Stalwart made.
- When a message has more than 1 MiB of HTML in all its parts together, the HTML is left out of `text`, with `textTruncated` and `hiddenTextRemoved` set. In list and search results the limit is 256 KiB, and `preview` has nothing from the HTML. What such a message shows is not known until all of it is read.
- IMAP mode: `text` is the visible text of the message, decoded. It was the stored body with its MIME source. `subject` in list and search results is decoded, and `hiddenTextRemoved` is set as in Stalwart mode. A message that cannot be read for certain gives less text or none, with `hiddenTextRemoved` set. See [IMAP mode](docs/agents/untrusted-mail.md#imap-mode).
- The first list or search of a message reads its body from Stalwart to make the preview. `inbaid` keeps the preview in memory after that.

## v0.1.0-beta.4 (2026-12-23)

Beta release. Changes since `v0.1.0-beta.3`. Read the **Upgrade** line under Changed before upgrading.

### Added

- `inbai upgrade` upgrades a Docker-mode install on Linux or macOS with one command. It downloads the newest release and checks it, makes a full backup, replaces `inbai` and `inbaid`, runs `inbai init`, waits until `inbaid` answers, and runs `inbai doctor`. `--version` chooses a release, `--dry-run` prints the plan, `--yes` skips the question, and `--no-backup` skips the backup. It works from this version on: to get to this version, use the install script once more. See [Upgrade](docs/guides/install.md#upgrade).
- `inbai backup --full` backs up a Docker-mode install with one command: both databases, `config.json`, the stack folder, and the programs. It stops `inbaid` and Stalwart for the copy and starts them again, also when a step fails. `<folder>/bin/inbai restore --full <folder>` rolls back to that folder. Mail stays as it is, unless you add `--with-mail`. See [Backup](docs/guides/backup.md#back-up-an-install-made-by-inbai-init).

### Changed

- **Upgrade:** inbAI now runs Stalwart 1.3.2: both Compose stacks name `stalwartlabs/stalwart:v1.3.2`. Stalwart has withdrawn 1.3.1 and names 1.3.2 as its replacement. An existing install moves to it when you upgrade to this version: the `inbai init` after the install script pulls the image and recreates the Stalwart container. Back up first, as in [Backup](docs/guides/backup.md). A hand-run stack in `deploy/compose` needs the new `compose.yaml`.
- `inbai init` needs no flags on a host that is already set up. Without `--domain` it uses the stored domain, and a first run still needs `--domain`. On a public host it keeps the public install without `--public`, where it stopped with an error before, and prints one line that says so. `--local` still switches the host back to a local trial. On an install made with `--url` or `--no-docker`, give that flag and `INBAI_RECOVERY_PASSWORD` again. See [Run init again](docs/guides/cli.md#run-init-again).
- `install.sh` says when it upgrades: it prints the old and the new version, and that `inbai init` is the next step. The output of a first install is unchanged. See [Upgrade](docs/guides/install.md#upgrade).

### Fixed

- `inbai init` on an install made with `--url` or `--no-docker` no longer switches to Docker mode when those flags are left out. It stops and says what to give.

## v0.1.0-beta.3 (2026-12-23)

Beta release. Changes since `v0.1.0-beta.2`. No upgrade steps.

### Added

- The MCP tool `get_attachment` returns one attachment of a message, over `/mcp` and over `inbai mcp serve`. It takes the `blobId` that `get_message` returns and needs `read` on the inbox. Text, XML, and JSON come back as text, and everything else as base64, with nothing unpacked. The limit is 1 MiB; a larger file is refused with an error that names the REST route and the `inbai` command. See [Attachments](docs/agents/mcp.md#attachments).

## v0.1.0-beta.2 (2026-12-20)

Beta release. Changes since `v0.1.0-beta.1`.

### Changed

- The notes of a GitHub Release are now the version's section of `CHANGELOG.md`. A maintainer starts a release from the Release workflow on `main`, and a dry run rehearses it without publishing anything. See [Tag and publish](docs/contributing/releasing.md#tag-and-publish).

### Fixed

- `install.sh --dry-run` now names the release it would install, not `<latest>`.

## v0.1.0-beta.1 (2026-12-20)

First beta release. Changes since `v0.1.0-alpha.8`. Read the **Upgrade** lines under Changed before upgrading.

### Added

- A new guide, [Replace a leaked secret](docs/guides/leaked-secrets.md), shows how to replace the operator token, the operator password, the database password, the Stalwart API key, a client secret, or an agent key, and how to check that the old value is refused.
- A new guide, [Install inbAI with an AI assistant](docs/guides/ai-install.md), lets a chat assistant such as Claude or ChatGPT guide a person through a public install one step at a time. It never asks for a secret. `make docs-check` fails when one of its commands is not in the public host, install, domain setup, or quickstart guide.
- `inbai agent delete <name>`, or `DELETE /v1/agents/{name}`, removes an agent with its credentials, keys, registration, connections, grants, and webhooks. Its tokens stop on their next call and audit rows stay. An agent that owns an inbox is refused with `409` naming those inboxes. Operator only. See [Delete an agent](docs/guides/agents.md#delete-an-agent).
- The `inbaid` request log has a `client` field with the caller's IP address: the peer address, or the right-most `X-Forwarded-For` entry when the peer is loopback, such as Caddy. The log now holds personal data. See [Request logs](docs/guides/troubleshooting.md#request-logs).
- Failed credentials are limited per client address. A bearer that `/v1` or `/mcp` refuses with `401`, and a wrong code on `POST /v1/register` or the sign-in page, count as failures. An address with 10 failures in one minute gets `429` with `Retry-After: 60` on those routes until the minute has passed. Registration stays open for every other address. Loopback and private addresses are never limited, and an IPv6 address counts with its `/64`. The notes in [ADR 0012](docs/adr/0012-connect-code-registration.md) and [ADR 0014](docs/adr/0014-authorization-code-sign-in.md) say what is limited and what is not.
- `inbai doctor` ends with a `Registration` line that says whether anyone with the connect code can register an agent, and how many have. It reads `GET /v1/connect-code` and never changes the exit code. A new section, [What public mode puts on the internet](docs/guides/public-host.md#what-public-mode-puts-on-the-internet), says which routes a public host serves and what guards them.
- `inbai` warns on standard error when its API URL is `http` on a host that is not loopback, because the token travels unencrypted. `inbaid serve` warns on standard error when `--addr` is not a loopback address, and again when no public URL is set. Both are warnings only: standard output and exit codes do not change.
- `inbai agent credential revoke <client-id>`, or `DELETE /v1/credentials/{id}`, revokes one of an agent's client credentials without suspending the agent. Its secret gets no new token, and its access tokens are refused on their next request. Its other credentials, keys, and grants stay. Operator only. See [Replace a client secret](docs/guides/agents.md#replace-a-client-secret).

### Changed

- **Upgrade:** inbAI now runs Stalwart 1.3.1 exactly, not the newest 1.x: both Compose stacks name `stalwartlabs/stalwart:v1.3.1`. Two installs of the same release now run the same mail server. An existing install moves to it on the next `inbai init` with the same flags, which pulls the image and recreates the Stalwart container. Back up first, as in [Upgrade Stalwart](docs/guides/public-host.md#upgrade-stalwart). A hand-run stack in `deploy/compose` needs the new `compose.yaml`.
- **Upgrade:** one sender domain may now send 100 messages an hour to one address from the internet, up from 25. An existing install gets the new value on the next `inbai init` when the stored limit is 25 an hour, also when you set 25 yourself. Any other value stays. See [Limits on mail from the internet](docs/guides/install.md#limits-on-mail-from-the-internet).
- **Upgrade:** `INBAI_STORAGE_QUOTA_BYTES=0` stops `inbaid` at start. It meant no storage cap for new inboxes. Write `INBAI_STORAGE_QUOTA_BYTES=unlimited` now. See [What 0 means for each limit](docs/guides/install.md#what-0-means-for-each-limit).
- **Upgrade:** one inbox's storage quota no longer clears with `0`. Write `inbai inbox quota set <inbox-id> unlimited`, or `{"limitBytes":"unlimited"}` on `PUT /v1/inboxes/{id}/quota`. `0` is now `400` and leaves the cap as it was. `GET /v1/inboxes/{id}/quota` and the MCP tool `get_quota` answer `"limitBytes":"unlimited"` for an inbox with no cap, and `GET /v1/me` answers `"storageQuotaBytes":"unlimited"` when new inboxes get no cap. Before, both were `0`. Caps that are set stay as they are.
- **Upgrade:** `inbai connect-code limit 0`, or `{"limit":0}` on `PUT /v1/connect-code/limit`, now lets no agent register. It meant no limit. Write `inbai connect-code limit unlimited`, or `{"limit":"unlimited"}`, now. A limit of `0` stored before the upgrade is read as `unlimited` once, when `inbaid` first starts on the new release, and so is `0` in an older backup file. `GET /v1/connect-code` answers `"agentLimit":"unlimited"` for no limit.
- **Upgrade:** `INBAI_AGENT_INBOX_LIMIT` accepts `unlimited`. It stopped `inbaid` at start before, so a server that set a high number for no limit can write `unlimited` now. `0` still stops agents from creating inboxes. `GET /v1/me` answers `"inboxLimit":2147483647` for `unlimited`, as the send limits do.
- **Upgrade:** with `--public`, Caddy writes an access log line for each request to the container log, and Docker keeps at most five files of 10 MB each for the `caddy` container. Caddy writes `Authorization` and `Cookie` as `REDACTED`. The log holds IP addresses. Run `inbai init --public` again on an existing public install to get the access log and the cap. See [Run inbAI on a public host](docs/guides/public-host.md#4-set-up-the-server).
- **Upgrade:** agent names now follow a fixed rule, like inbox names: 1 to 64 of `a-z`, `0-9`, `.`, `-`, `_`, starting and ending with a letter or digit. Agent create and key create refuse any other name with `400`. Existing agents keep working and can still be suspended and deleted; one with a name outside the rule gets no new key. See [Create an agent](docs/guides/agents.md#create-an-agent).

- `inbai domain add` prints the DNS records as two tables, `Required` and `Optional`, with the columns Type, Host, Priority, Status and Value. Host is relative to the DNS zone, which an NS lookup finds and the header names; `--dns-zone` sets it by hand. See [Print and check the records](docs/guides/domain-setup.md#print-and-check-the-records).
- In that table the RSA DKIM value is one line without quotes, and the MX priority has its own column. A zone with no DKIM record yet gets a `DKIM: not ready yet` line instead of the line that says all records are published.
- `inbai domain add --format zone` prints the old output: the zone file, then one status line per MX and TXT record. Anyone who parses the text output must switch to `--format zone` or `--json`. `--json` only gains fields: `dnsZone`, and `host`, `value`, `required`, and `priority` (MX only) on each item of `checks`.
- `inbai init --public` prints its `Required DNS records` in the same table, and its last line names `inbai domain add --format zone` for the full zone. `init --json` is unchanged.
- The install guide has a table, [What 0 means for each limit](docs/guides/install.md#what-0-means-for-each-limit), and `inbaid help serve` says what `0` does for each limit and retention variable. For a limit `0` now means zero and `unlimited` means no limit, as the **Upgrade** lines above say. For retention `0` still keeps everything.
- The release doc now says what beta promises: what stays stable, what can change in any release, what is experimental, and which version gets security fixes.
- A `429` from a send limit names the limit, its value, and when it resets, in place of `send quota exceeded`, and has a `Retry-After` header. MCP tool errors show the same text. See [A send fails with 429 send limit reached](docs/guides/troubleshooting.md#a-send-fails-with-429-send-limit-reached).
- Mail between inboxes on this server counts only toward the limit per inbox. The daily limits per sender domain and per workspace, and the per-minute limit per recipient domain, now count only mail to other servers. A subdomain of this server's domains counts as another server. See [Change the send limits](docs/guides/install.md#change-the-send-limits).
- **Upgrade:** `0` on one of those three limits no longer stops mail between inboxes on this server. If you use one as a stop switch, set `INBAI_QUOTA_INBOX_DAILY=0`, which stops all sending.
- Docs and examples say Grok Build where they said Cursor. The product was renamed. The config folder `.cursor` and the paging and event cursors keep their names.
- `examples/cursor/` moved to `examples/grok-build/`, so a link to the old folder no longer resolves.
- The docs say that message list and search show the Inbox folder only, so mail filed as spam is not listed. The AI install guide says that `All <n> checks pass.` counts the `Registration` line too.
- New example pages for Claude Code, Grok Bot and OpenBot.
- The install script, the Homebrew formula and the help text now use the new GitHub organisation `keystonelabs-hub`. The documented brew command is now `brew install keystonelabs-hub/tap/inbai`. Existing installs need no step, and the old tap name keeps working through GitHub's redirect.
- `inbai backup` and `inbai restore` read `databaseUrl` from the config file when `INBAI_DATABASE_URL` is not set, so after Docker-mode `inbai init` they need no variable. The variable still wins. Both take `--config`, and neither prints the database address, not in an error either. The [backup guide](docs/guides/backup.md) now starts with an install made by `inbai init` and has a section on rolling back an upgrade.
- The docs and the `inbaid` help text now label IMAP mode, sign-in by URL, and running several `inbaid` replicas as experimental. What that means is in [What beta promises](docs/contributing/releasing.md#what-beta-promises).
- The `wait_for_message` docs and tool description now say that a `timeoutSeconds` above 25 is cut to 25, and that an empty result does not mean no mail arrived: without the Stalwart ingest hint a change can be recorded up to about 30 seconds after the mail. Pass `after` on the next call.
- The Go module path is now `github.com/keystonelabs-hub/inbai`. Nothing changes for installs; only people who build from source with their own tooling notice.
- **Upgrade:** `POST /v1/register` refuses a field other than `code` and `label` with `400` and `unknown field "<name>"`, as every other `/v1` route does. Before, it ignored the field. An MCP tool refuses an argument its `inputSchema` does not list with the tool error `unknown argument "<name>"` and does nothing. Before, it ignored the argument. A client must send only the documented fields and arguments. `POST /oauth/register` and the Stalwart ingest hook still ignore fields they do not know.
- **Upgrade:** sends through inbAI no longer count toward Stalwart's limit of 25 messages per clock hour per sender domain and recipient address. The limit still applies to mail from the internet. A new install has this from the start. On an existing install, run `inbai init` again with the same domain and flags. Until then, the 26th send in a clock hour to one recipient is `502`. The same rerun lets inbAI's accounts on Stalwart make more than four calls at the same moment. Until then, a call that Stalwart stays too busy for is `503`.
- **Upgrade:** the default send limits go up for a server that did not set the variables: per inbox a day from 50 to 500 (`INBAI_QUOTA_INBOX_DAILY`), per sender domain a day from 500 to 5000 (`INBAI_QUOTA_DOMAIN_DAILY`), per workspace a day from 5000 to 20000 (`INBAI_QUOTA_WORKSPACE_DAILY`), and per recipient domain a minute from 30 to 60 (`INBAI_RATE_RECIPIENT_PER_MINUTE`). To keep the old limits, set the four variables to 50, 500, 5000 and 30. The four variables now accept `unlimited`. See [Change the send limits](docs/guides/install.md#change-the-send-limits).
- **Upgrade:** Stalwart writes its log to the container log, so `docker compose logs stalwart` shows what the mail server did with each message. Before, the log was empty. `inbai init` adds a log target at level `info` and leaves one an operator set alone. It also turns off Stalwart's default file log target, because the image has no folder for it. Docker keeps at most five files of 10 MB each for the `stalwart` container. The log holds mail addresses and IP addresses. On an existing install, run `inbai init` again with the same domain and flags to get the log, the cap, and the file log turned off. A hand-run stack in `deploy/compose` needs the new `compose.yaml` for the cap. See [Read the mail server's log](docs/guides/troubleshooting.md#read-the-mail-servers-log).
- `NOTICE` now names Keystone Labs ApS as the copyright holder. The links in `GOVERNANCE.md`, `CODE_OF_CONDUCT.md` and `CONTRIBUTING.md` point at the `keystonelabs-hub` organisation.
- **Upgrade:** `POST /v1/grants`, `POST /v1/inboxes/{id}/shares`, `PUT /v1/inboxes/{id}/allowlist`, `PUT /v1/retention` with an inbox, and `POST /v1/webhooks` answer `404` for an inbox id that has no inbox. `POST /v1/grants` answers `404` for an agent name no credential has. A script that grants before it creates the agent or the inbox must create them first.
- These five writes now ask the mail server whether the inbox exists. While it is down they fail with `502` and store nothing. Clearing an allowlist, removing a grant, share or webhook, and setting the server default retention do not ask it.
- The file headers in the Go sources and in `packaging/` name Keystone Labs ApS as the copyright holder.

### Fixed

- An `Idempotency-Key` that holds a control character, such as a line break, is `400` on create, generate, send, and reply, and in the MCP tool `create_inbox`. Before, it was accepted.
- `inbai init` works when the shell's umask is 077 or 027. It sets the modes of the `initdb` directory and its SQL file, which the PostgreSQL container must read, and repairs ones an earlier failed run left. A failed `docker compose up` now also prints the `docker compose logs` command for the stack.
- `inbai init` now removes the service account's earlier API keys from the mail server when it issues a new one. If the removal fails, init stops with an error and saves nothing, and a rerun tries again.
- `inbai doctor` now reports an `A` record of the mail host or the API host that points to another address, as a `fix` line that names both addresses. A passing report gets an `Address <mail host>: ok` line. The new flag `--address` names this server's public IPv4 address. When `doctor` cannot know it, the line says `not checked`. See [Troubleshooting](docs/guides/troubleshooting.md#inbai-doctor).
- A retry of `POST /v1/inboxes` or the MCP tool `create_inbox` with the same `Idempotency-Key` returns the first inbox when only the letter case or the surrounding spaces of the name changed, for an operator and for an agent with `inbox:provision`. Before, it was `409`. A key stored before the upgrade under a mixed-case name gets that `409` once more on a retry.
- The first `inbai domain add` for a new domain no longer prints the records before the DKIM keys exist. The run that creates the domain checks every second for up to 30 seconds, and says `Waiting for the DKIM keys...` on standard error. `--format zone` prints the `DKIM: not ready yet` line on standard error when the zone has no DKIM record, `--json` has `dkimReady`, and `inbai doctor` fails with a `DKIM` line for a zone without one. See [Print and check the records](docs/guides/domain-setup.md#print-and-check-the-records).
- `inbai doctor` no longer fails on DNS records that inbAI does not need. It checks the same required, optional and not-needed split as `inbai init`: a missing required record fails, an optional record such as `_smtp._tls` shows as `optional, not published` and never fails, and a record that is not needed gets no line. `--json` adds `"optional": true` on the optional checks. Before, `inbai doctor --wait` could never pass for a zone with only the required records. See [Troubleshooting](docs/guides/troubleshooting.md#inbai-doctor).
- The last round of `inbai doctor --wait` now runs and no longer ends with `context deadline exceeded`. It gets at least 30 seconds, so `--wait` can end up to 30 seconds late.
- Webhook deliveries no longer wait when the database clock runs ahead of the server clock.
- More than four calls at the same moment no longer fail. Before, some of them answered `502` with `internal error`. `inbai init` now lifts Stalwart's limit on calls at the same moment for the service and operator accounts. A call that Stalwart refuses for that limit, or for its limit per minute, is sent again a few times within about half a second. When Stalwart still refuses it, the answer is `503` with `the mail server is busy, try again` and `Retry-After: 2`, and the MCP tool error has the same text. See [A send fails with 503](docs/guides/troubleshooting.md#a-send-fails-with-503-the-mail-server-is-busy).
- Creating an inbox with a name the mail server cannot take is `400` with the reason in `detail`, on `POST /v1/inboxes`, `POST /v1/inboxes/generate`, and the MCP tool `create_inbox`. The names are an empty name, one with `@`, `/`, a space, or a control character, and one that starts or ends with a dot or holds two dots in a row. Before, it was `502`. A line break or NUL in a search query, or in the type of an attachment, that the IMAP backend refuses is `400` too. Before, it was `502`.
- A name with a character outside letters, digits, dots, and the symbols `` !#$%&'*-=?^_{|}~` ``, such as a zero-width space, is `400` with the reason on create and generate. Before, the mail server refused it and the answer was `502`. A create the mail server refuses as `invalidPatch` is `400` too. A name with `+` is `400` as well. **Upgrade:** an inbox with `+` in its name never got its own mail: mail for `name+tag@` went to `name`. `inbai doctor` names such inboxes. Delete such an inbox and create one with another name. A new name with `+` is `400`. Inboxes that already have one are not touched, and mail to `name+tag@` still reaches `name`.
- Creating an inbox with a name longer than 64 bytes is `400` with the reason in `detail`, on `POST /v1/inboxes`, `POST /v1/inboxes/generate`, and the MCP tool `create_inbox`. SMTP allows at most 64 octets before the `@`, and other mail servers may refuse to send to a longer address. A generated name is the prefix plus five digits. A generate of more than 50 inboxes is a job, which fails with the reason in its `error` field and creates nothing. **Upgrade:** a script that created names over 64 bytes on purpose now gets `400`. Inboxes that already have a longer name are not touched.
- List, search, send, message delete, and inbox delete answer `404` with `inbox was not found` for an inbox id the mail server does not have. Before, they were `200` with an empty list, `502`, or `204`. A `serverUnavailable` from the mail server is `404` only when it then confirms the account is gone, so an outage stays `502`. An empty first page costs one more mail server call.
- `GET` and `PUT /v1/inboxes/{id}/quota` answer `404` with `inbox was not found` for an inbox id the mail server does not have. Before, they were `502` with `internal error`. The message routes answer the same `404` when the mail server says the id is no account. `inbai inbox quota get` and `set` stop with `is not in the config` for an address that is not in the config file, as the other inbox commands do. Before, they sent the address as an inbox id.
- A rerun of `inbai init` without `--hostname`, `--api-host`, `--pg-port`, `--https-port`, `--smtp-port`, or `--recovery-port` keeps the value the first run stored. It used to go back to the default, such as `mail.<domain>` or `api.<domain>`. A flag you give still changes the value, and `init` prints one line that says what changes. The SMTP port still moves to 25 with a first `--public` and back with `--local`.
- Reading, downloading an attachment of, or replying to a message the inbox does not have is `404` with `message was not found: <messageId>`, and the MCP tools show the same text. Before, it was `502` with `internal error`. Any other mail server failure is still `502`.
- A JSON body with a field the route does not have is `400` with `unknown field "<name>"`. Before, the detail said `request body is not JSON`.
- A send that Stalwart does not queue is `502` with `mail server refused the request: notQueued:` and Stalwart's reply. Before, it was `202` and the mail was lost. `inbaid` removes the stored copy and gives the send back to the quota. See [A send fails with "mail server refused the request"](docs/guides/troubleshooting.md#a-send-fails-with-mail-server-refused-the-request).
- `inbai init --public` no longer shows a carrier-grade NAT or reserved address (such as one in `100.64.0.0/10`) as the value of the API `A` record. It shows the placeholder, as it does for a private address.
- inbAI refuses a grant or setting for an inbox that does not exist. A grant, a share, a sender allowlist with senders, an inbox retention setting, and a new webhook answer `404` with `not found: no inbox has id <id>` and store nothing. A grant for an agent name no credential has is `404` too. A caller without the permission still gets `403`. Before, these were stored.
- The hourly retention sweep goes on with the next inbox when an inbox is deleted while it runs. Before, it stopped at that inbox with `inbox was not found`, and `POST /v1/retention/run` answered `404`. Any other error, such as a busy mail server, still ends the sweep.
- A new inbox starts with nothing stored for its id. When the mail server gives a new inbox the id of an inbox that is gone, `inbaid` first removes the grants, webhooks, sender allowlist, retention setting, and event cursor still stored for that id. If that removal fails, the create fails and the new inbox is deleted again.

## v0.1.0-alpha.8 (2026-12-18)

Pre-alpha release. Changes since `v0.1.0-alpha.7`. Read the **Upgrade** line under Changed before upgrading.

### Added

- **More mail domains.** One server serves several mail domains. `inbai domain add --domain example.org` adds a domain, which starts operator-only: the operator creates inboxes in it and agents do not. `inbai domain open` and `inbai domain close` change that on the next request, with no restart, and `inbai domain list` prints each domain. `POST /v1/inboxes`, `POST /v1/inboxes/generate`, the MCP tool `create_inbox`, `inbai inbox create`, and `inbai inbox generate` take an optional `domain`; without it the inbox is in the config domain as before. `GET /v1/me` and `whoami` list the domains the caller may create inboxes in as `domains`. An agent that names a domain that is not open gets `403`, with the same answer for a domain the server does not have. Closing a domain leaves its inboxes working. The routes are `GET /v1/domains` and `PUT /v1/domains/{name}`, operator only, and the list needs PostgreSQL. The decision is in [ADR 0016](docs/adr/0016-mail-domain-list.md).
- MCP `initialize` gives a client a title and icons to show for the server. `serverInfo.title` is `inbAI` from revision `2025-06-18` on, and with revision `2025-11-25` `serverInfo.icons` holds a 64 by 64 pixel PNG and an SVG as `data:` URIs. `serverInfo.name` stays `inbai`. Whether an app shows them is up to the app (#152).

### Changed

- **Upgrade:** `inbai domain add --domain <name>` for a domain other than the config domain also asks the running `inbaid` to put the domain on its list. When `inbaid` does not answer, or runs without PostgreSQL, the command still creates the domain in Stalwart and prints the records, and then exits 1. Before, it exited 0 and did not need `inbaid`. `inbai domain add` for the config domain is unchanged.
- A backup also holds the mail domain list. A file written by an earlier version restores and leaves the list as it is.
- `inbai init` in Docker mode ends with one grouped summary: `Save now` (the connect code), `Connect agents`, numbered `Do next` steps, and `Server`. `init --public` adds `Required DNS records`, with each record that mail needs in full and its status, names the optional records, and counts the ones an inbAI host does not need. The API `A` record shows this server's address when the mail host name already resolves to one public IPv4 address that this server has; otherwise it keeps the placeholder. `init --public` now makes the connect code after the service step, so a Ctrl-C there leaves no code that nobody saw. The flat lines such as `Domain ... is ready.`, `Public URL is ...`, and `Next: publish ...` are gone from Docker mode; a script that read them must read `--json` instead. `--json` keeps its keys and adds `required` to each `mailDnsRecords` item. External mode and `inbai domain add` print what they did before.
- The operator's `GET /v1/inboxes` and `inbai inbox list` show an inbox in another domain with its own address. Before, every address ended in the config domain.

### Fixed

- `wait_for_message` returns each change as `id`, `kind`, and `subject`. Before, it returned a full message with an empty `preview`, a zero `receivedAt`, and an empty `authentication`, and `subject` held the kind. `subject` still repeats `kind`, so a caller that reads `id` or `subject` is not affected. `get_message` reads the message.
- The MCP tools `list_messages` and `search_messages`, and the REST list and search routes, no longer return `"authentication":{}` for every message. Before, that empty object read as "no SPF, DKIM, or DMARC result" when the real results were `pass`. List and search entries now have no `authentication` key, and `get_message` and `GET /v1/inboxes/{id}/messages/{messageId}` return it as before, with an empty object meaning nothing was recorded. A caller that read `authentication` from a list entry now finds the key absent: read the message to get the results.

## v0.1.0-alpha.7 (2026-12-14)

Pre-alpha release. Changes since `v0.1.0-alpha.6`. Read the **Upgrade** line under Changed before upgrading.

### Changed

- **Upgrade:** `POST /oauth/authorize` answers a correct code with status `200` and a page that sends the browser on to the redirect URI, by a refresh and a link. Before, it answered `303`. A browser is not affected. A program that read the `Location` header of that answer must read the target from the page, or register with `POST /v1/register` (#150).

### Fixed

- Sign-in by URL works with an app whose redirect URI redirects again, such as Grok Build. Before, the browser blocked the second redirect under the page's `form-action` rule, and pressing Connect did nothing (#150).
- The outbound port 25 check of `inbai init --public` connects over IPv4 only, as the mail server does. Before, on a host with IPv6 it could connect over IPv6 and report the port open while IPv4 was blocked (#149).

## v0.1.0-alpha.6 (2026-12-14)

Pre-alpha release. Changes since `v0.1.0-alpha.5`. Read the **Upgrade** lines under Changed before upgrading.

### Changed

- **Upgrade:** MCP `initialize` answers with the revision the client asked for when it is `2025-11-25`, `2025-06-18`, or `2025-03-26`, and with `2025-11-25` otherwise. Before, every client was answered `2026-07-28`, which this server does not implement (it needs `server/discover` and no `initialize`). A client that pinned `2026-07-28` now negotiates `2025-11-25` (#106).
- **Upgrade:** Over HTTP, a request other than `initialize` whose `MCP-Protocol-Version` header names another revision is `400` with a plain-text body. A request without the header is served as before (#106).
- **Upgrade:** `/mcp` and `inbai mcp serve` accept a JSON-RPC batch of at most 50 messages. A longer batch is refused with error `-32600`. A JSON-RPC response sent by a client gets no reply (#106).
- **Upgrade:** `inbai init --public` now serves the API over HTTPS at `https://api.<domain>` through a Caddy container (`caddy:2`, host networking, so public mode needs a Linux host). Stalwart's HTTPS listens on `127.0.0.1:8443` instead of public port 443, and `--public` rejects 80 and 443 for any of its port flags. Port 25 stays public. Run `inbai init --public` again on an existing public install: it rewrites the stack, moves Stalwart off public 443 and starts Caddy, and keeps the data, passwords, API key, and tokens. Then publish the A record it prints, open port 80, restart `inbaid serve` to read the new `publicUrl`, and run `inbai doctor`. Anything Stalwart served on public 443, such as an MTA-STS policy, is no longer reachable there. `--api-host` is optional and defaults to `api.<domain>`. A local install, one without `--public`, is unchanged (#109).
- **Upgrade:** A rerun of `inbai init` in Docker mode creates a connect code when the server has none, and prints it once. Registration is open once a code exists: anyone who holds the code can register an agent, up to the agent limit. `inbai connect-code off` closes registration, and `inbai connect-code rotate` replaces the code (#115).
- **Upgrade:** No caller but the operator can set a storage quota above the server default or clear it. This applies to an agent with `manage` when it sets a quota, and to an agent with `inbox:create` or `inbox:provision` when it creates an inbox (#113).
- **Upgrade:** An agent that calls `GET /v1/inboxes` gets the inboxes it holds a grant on, with its permissions. Before, it got `403`. `DELETE /v1/inboxes/{id}` is allowed for the inbox's owner as well as the operator (#113).
- **Upgrade:** `inbai agent create` and `POST /v1/agents` refuse the names `operator` and `anonymous`, and names that start with `agent-`. An existing agent with such a name keeps working (#115).
- **Upgrade:** The protected-resource metadata names `<public URL>/mcp` as `resource`. Before, it named the bare public URL. It is also served at `/.well-known/oauth-protected-resource/mcp`, and a `401` on `/mcp` points there (#119).
- **Upgrade:** A rerun of `inbai init --public` on a Linux host with systemd installs or replaces `/etc/systemd/system/inbaid.service`, writes a drop-in beside it, and restarts `inbaid`. An override made with `systemctl edit` is kept and still wins. A unit file edited in place is replaced. `--no-service` skips this (#124).
- **Upgrade:** The Compose stack sets `restart: unless-stopped` on its containers, so they start again after a reboot. An existing install gets this when `inbai init` runs again with the same domain and flags; the rerun recreates the containers and keeps the volumes (#122).
- **Upgrade:** `inbai init --public` checks first that the SMTP port, 80, and 443 are free, and stops before it writes anything when one is taken. A rerun on a host that is already a public install skips the check. `--skip-preflight` turns it off (#123).
- **Upgrade:** The hand-run Compose stack in `deploy/compose` binds Stalwart's HTTPS to `127.0.0.1:8443` (`HTTPS_BIND`). Before, it published port 443 on every interface, which exposed Stalwart's own JMAP and management API. After `docker compose up -d`, change `stalwartUrl` in `config.json` from `https://127.0.0.1` to `https://127.0.0.1:8443`, or `inbai domain` and `inbai doctor` no longer reach Stalwart. Anything Stalwart served on public port 443 is no longer reachable from outside. The steps are in the [Compose stack README](deploy/compose/README.md) (#134).
- **Upgrade:** `/mcp` checks the `Origin` header before the token, as MCP requires against DNS rebinding. A request with an `Origin` that is neither the origin of the public URL nor a loopback origin (`localhost`, `127.0.0.1`, or `[::1]`, any port) is `403`. A request without `Origin` is served as before, which covers the CLI, server-side agents, and hosted clients (#130).
- **Upgrade:** On a host that is a public install, `inbai init` without `--public` refuses before it changes anything, with exit code 2. Before, it silently switched the host back to a local trial: SMTP returned to loopback and outside mail stopped. Give `--public` to keep the host public, or the new `--local` to switch it back. `--local` removes Caddy and clears the `publicUrl` that `--public` wrote; a `publicUrl` set by hand and the `inbaid` service stay. A local install with a `publicUrl` set by hand no longer counts as a public install, so `init --public` checks the ports on it (#136).
- **Upgrade:** In external mode, `inbai init` refuses `--public`, `--stack-dir`, `--pg-port`, `--https-port`, `--smtp-port`, and `--recovery-port` with exit code 2. Before, it ignored them, so `--public` with `INBAI_RECOVERY_PASSWORD` left in the shell set up no Caddy, no public URL, and no service, without a word. In external mode the first line on standard error says what selected it. `--hostname` must be a DNS host name and is lowercased (#138).
- **Upgrade:** `inbai init --public` and `inbai service install` follow the stored `apiUrl`. When it is an `http` URL on a loopback host with a port, Caddy proxies to that address and the service starts `inbaid serve --addr` with it. Before, both used `127.0.0.1:8787` whatever the URL said. An install whose `apiUrl` names another loopback port gets the new address the next time either command runs (#137).
- The `401` detail on `/v1/*` and `/mcp` names `POST <public URL>/v1/register` (#115).
- A backup also holds agent registrations, the connect code hash, agent key hashes, registered OAuth clients, and connections. It never holds an authorization code, a refresh token, or a reconnect code, so after a restore every client that signed in through the browser signs in again (#114, #115, #119, #120).
- `inbai mcp serve` returns the same message fields as `/mcp`: `from`, `replyTo`, `receivedAt`, `messageId`, `inReplyTo`, `references`, the attachment `blobId`, and `authentication` and `senderAllowed`, which an agent uses to judge untrusted mail. An agent on stdio no longer sees an empty `authentication` object (#112).
- `inbai doctor` checks that the public URL's host has an IPv4 address and a trusted certificate, instead of checking the mail host on port 443. Without a public URL it checks as before (#109).

### Fixed

- `inbai init` in Docker mode catches Ctrl-C and `SIGTERM`, switches Stalwart out of recovery mode, and exits with code 130 or 143 without writing `config.json`. Before, an interrupted `init` left Stalwart in recovery mode, and the restart policy brought it back that way after a reboot. A Stalwart container in recovery mode now has no restart policy, so one left by `kill -9` or a power cut stays stopped. When Stalwart does not answer, `inbai doctor` names the command that shows the stack's state and says to run `inbai init` again (#132).
- A rerun of `inbai init` without `--public` stops and removes the Caddy container that an earlier `--public` run started. Before, it kept ports 80 and 443 and kept serving the API host. The certificate volume and the `Caddyfile` are kept (#133).
- The hand-run Compose stack in `deploy/compose` has an optional `caddy` service (`docker compose --profile public up -d` with `API_HOST` set) that serves the API over HTTPS with the same route list as `inbai init --public`, and it passes `INBAI_PUBLIC_URL` to `inbaid`, so sign-in by URL works there (#134).
- MCP `initialize` reports the build version in `serverInfo.version`. Before, it was always `0.0.0-dev` (#131).
- A rerun of `inbai init --public` that changes the Caddyfile, for another API host or API URL, restarts Caddy. Before, the running Caddy kept the old file (#137).
- The port check of `inbai init --public` looks at every address of the host, IPv4 and IPv6, and names the address that answered. Before, it dialled `127.0.0.1` only and missed a listener bound to one other address (#139).
- In IMAP mode a message's text is at most 1 MiB and `textTruncated` marks a cut body, as on Stalwart. Before, the IMAP backend returned the whole body (#140).
- `inbaid serve` without a config file names the file it looked for and says to run `inbai init`. Before, it said `INBAI_OPERATOR_TOKEN is required` (#141).
- The `reply_message` tool declares its optional `subject` argument (#142).
- `inbai init` prints the stack's path as it is in the commands it suggests. Before, backslashes were doubled on Windows (#143).

### Added

- **Connect code.** One code per server lets an agent register itself: `POST /v1/register` with the code answers with a new agent id, an agent key, and the MCP URL. The server chooses the id. A wrong code is `401`; there is no lockout, and refusals are counted and audited at most once a minute. The server holds at most 100 registered agents by default (`inbai connect-code limit <n>`, `0` for no limit). `inbai init` prints the first code, and `inbai connect-code status|rotate|on|off|limit` and `inbai agent list` manage it. Registration needs PostgreSQL and the Stalwart backend. See [ADR 0012](docs/adr/0012-connect-code-registration.md) (#115).
- **Agent keys.** A long-lived credential, `inbai_ak_…`, for a client that can only send one fixed `Authorization` header. It works on `/v1/*` and `/mcp` with its agent's grants and never as the operator. An agent has at most 10 keys that are not revoked. The operator issues, lists, and revokes them with `inbai agent key create|list|revoke`. See [ADR 0013](docs/adr/0013-agent-keys.md) (#114).
- **Sign-in by URL.** A hosted MCP client that takes only a URL signs in through a page on the server that asks for the connect code. Each sign-in becomes its own agent. It uses the authorization code grant with PKCE, client ID metadata documents or dynamic client registration (`POST /oauth/register`), and rotating refresh tokens. The tokens work on `/mcp` only. `INBAI_OAUTH_REDIRECT_HOSTS` restricts where a sign-in may send a person back to. The server keeps at most 10,000 registered clients; when that is full, the oldest client that no sign-in used makes room. Registration has no rate limit. The operator lists and revokes sign-ins with `inbai connection list|revoke`. Sign-in needs PostgreSQL, the Stalwart backend, and a public URL that is `https`, or `http` on a loopback host. See [ADR 0014](docs/adr/0014-authorization-code-sign-in.md) (#119, #126).
- **Reconnect codes.** `inbai agent reconnect <agent>` prints a code that works once within 15 minutes. Used where the connect code goes, it adds a key or a sign-in to that agent instead of making a new one. It is for a client that lost its key, was removed and added again, or must sign in again after a restore (#120).
- **Inbox ownership and sharing.** An agent with `inbox:create` creates inboxes it then owns, at most 10 by default (`INBAI_AGENT_INBOX_LIMIT`). The owner may send from them unless `INBAI_OWNER_SENDS=false`, may delete them, and may share `read`, `send`, `reply`, or `delete` that it holds itself with another agent and take it back. `GET /v1/me` returns the caller's id, limits, and inbox count. See [ADR 0015](docs/adr/0015-inbox-ownership-and-sharing.md) (#113).
- MCP tools for an agent's own inboxes, on `/mcp` and `inbai mcp serve`: `whoami`, `list_inboxes`, `create_inbox`, `delete_inbox`, `share_inbox`, `unshare_inbox`, `get_allowlist`, `set_allowlist`, and `get_quota`. Tools that delete or share carry `destructiveHint`, and read tools carry `readOnlyHint` (#116).
- `inbai service install` installs `inbaid` as a systemd service: the packaged unit, a drop-in with the user and the config path, `enable --now`, and a wait for `/healthz`. It uses `sudo` when the user is not root. `inbai init --public` runs it and still succeeds when the service cannot be installed. `inbai service status` and `inbai service uninstall` go with it (#124).
- `inbai init --public` also warns when outbound port 25 looks blocked and when the mail host's reverse DNS is missing or does not match (#123).
- `inbai init --public` prints the mail DNS records to publish, and `inbai doctor --wait <duration>` repeats the checks every 20 seconds until every line is `ok` or the time runs out (#125).
- `INBAI_PUBLIC_URL`, or `publicUrl` in the config file, sets the base URL `inbaid` advertises as the OAuth issuer and in `resource_metadata`. Set it to the HTTPS URL of a reverse proxy so remote MCP clients accept the metadata. The variable wins, and IMAP mode reads only the variable. The value is `https`, or `http` on a loopback host, with no path, and a bad value stops `inbaid` with exit code 2. Unset, behavior is unchanged (#105).
- `inbai init --api-host` sets the API host name for `--public` (#109).
- `packaging/install.sh` installs `inbai` and `inbaid` from a release archive after it checks the SHA-256, and `packaging/systemd/inbaid.service` runs `inbaid serve` as a service. See [Install](docs/guides/install.md) (#107).

### Project

- Decision records 0012 to 0015 are accepted. They describe connect codes, agent keys, authorization code sign-in, and inbox ownership (#108).
- The setup guides show the connect code and how to connect a first agent, by URL from an app or with one request (#121, #127).
- Documentation corrections for the operator, agent, and contributor guides (#110, #111).
- Decision records 0005 and 0006 carry a dated note on what `inbaid` holds in the process without a database. The MCP guide says the paging cursor is opaque, and the public host guide says systemd restarts `inbaid` until PostgreSQL answers (#144, #145, #146).

## v0.1.0-alpha.5 (2026-11-24)

Pre-alpha release. Changes since `v0.1.0-alpha.4`. No upgrade steps.

### Changed

- The agent guide in `docs/agents` is written for agents and tells them never to use the operator token. The operator's steps for issuing and managing agent credentials moved to [Agent credentials](docs/guides/agents.md). The MCP `initialize` result carries the same rule as `instructions` (#102).

## v0.1.0-alpha.4 (2026-11-24)

Pre-alpha release. Changes since `v0.1.0-alpha.3`. Read the **Upgrade** lines under Changed before upgrading.

### Security

- A message read reports SPF, DKIM, and DMARC only from the top-most `Authentication-Results` header our own server wrote. Mail submitted on our own server carries no verified results (#76, #86).
- Mail is sent only as the inbox: its own address or one the mail server lets it send as. A `reply` grant answers only the original sender. Another `to` also needs `send` (#71).
- `inbaid` refuses short signing keys and operator tokens, and no longer prints a generated signing key (#73).
- A webhook stops when its creator loses `read` on the inbox or is suspended (#72).
- An agent token is refused with `503` when the server cannot read whether the agent is suspended (#68).
- Only the agent that started a bulk job, or an operator, can read it (#67).
- Unexpected errors return a request id instead of their text. The listener limits header, request, response, and idle time, and `POST /oauth/token` accepts at most 4 KiB (#66).
- IMAP mode verifies certificates, supports STARTTLS, and refuses a plaintext login to a host that is not loopback unless `INBAI_ALLOW_PLAINTEXT_AUTH=1` (#77).
- The CLI escapes ids it puts in API paths (#52).
- The Compose stack uses a separate secret for PostgreSQL and the Stalwart recovery administrator, and quotes them safely (#70).

### Changed

- **Upgrade:** Run `inbai init` again with the same domain. The rerun gives the inbox, service, and operator roles the delete permissions they lacked (#82), sets Stalwart to write its own `Authentication-Results` header on every message (#86), stores an operator password for `domain relay` in Docker mode (#69), and rewrites the Docker-mode stack without port 587 (#85). An external Stalwart must be in recovery mode for the rerun.
- **Upgrade:** `inbaid serve` exits with code 2 when `INBAI_SIGNING_KEY` is shorter than 32 bytes or the operator token is shorter than 32 characters. A short key already in the database also stops startup. Values that `inbai init` and `inbaid` generate pass. The fix is in [troubleshooting](docs/guides/troubleshooting.md#secret-too-short-on-startup) (#73).
- **Upgrade:** In `deploy/compose`, replace `STALWART_RECOVERY_ADMIN=admin:<password>` with `STALWART_RECOVERY_ADMIN_PASSWORD=<password>`. It and `PG_PASSWORD` are now required (#70).
- **Upgrade:** IMAP mode: `INBAI_IMAP_TLS=1` is deprecated and prints a notice. Set `INBAI_IMAP_SECURITY` and `INBAI_SMTP_SECURITY` instead. Without them, ports 143, 587, and 25 use STARTTLS. A deployment that sends on port 587 with `INBAI_IMAP_TLS=1` needs `INBAI_SMTP_SECURITY=starttls` (#77).
- The stacks no longer publish port 587. Agents send through the API. `inbai init --submission-port` is ignored (#85).
- Events are deleted 30 days after they are logged (`INBAI_EVENT_RETENTION_DAYS`, `0` keeps them). Finished webhook deliveries are deleted after 7 days (`INBAI_DELIVERY_RETENTION_DAYS`). Done and failed jobs and old send counters are pruned too (#83).
- Webhooks are delivered concurrently, one POST at a time per webhook (`INBAI_WEBHOOK_WORKERS`, default 16). A failed delivery is retried for about 31 hours. After a failure, events for one webhook can arrive out of `id` order (#83).
- IMAP mode keeps mail unless `INBAI_RETENTION_DAYS` or `inbai retention` turns retention on (#51).
- Message lists are newest first (#74).
- An `Idempotency-Key` is held while its request runs and bound to that request. A concurrent repeat is `409`, and the same key with a different request is `422` (#78).
- Creating an inbox whose address exists is `409`. The `operator` and `service` accounts are not listed, created, or deleted as inboxes (#82).
- `wait_for_message` takes an `after` cursor and returns one. Without `after` it waits for new changes only. It needs a database (#56).
- `inbai doctor` only reads. It reports a domain Stalwart does not have instead of creating it, and does not fail on an IPv6 address (#65).
- `inbai login --client-id` and `inbai login --clear` keep `operatorToken` (#62).
- `inbai help`, `inbai help <command>` and `--help` on every command print full help; `inbai` and `inbaid` with no arguments print help instead of the version (#97).
- Commands that take an inbox address, such as `message list`, `message send --from`, and `inbox delete`, also accept a bare local part like `alice` and use the config domain, as `inbox create` does (#99).
- **Upgrade:** with several `inbaid` replicas, upgrade them together. A bulk job queued by this version and claimed by an older replica fails (#94).
- When `inbai init` times out, it prints Stalwart's state and log first and a hint that matches the cause (#92).

### Fixed

- `POST /v1/inboxes/generate` holds its `Idempotency-Key` while it runs and binds it to the prefix and count, like create, send, and reply. A concurrent repeat is `409` instead of a second batch or job, and the same key with another prefix or count is `422` instead of the first result (#98).
- Message delete, the retention sweep, and `inbai inbox delete` work on Stalwart after the `inbai init` rerun (#82).
- Deleting an inbox removes its grants, webhooks, allowlist, retention setting, event cursor, and create `Idempotency-Key` (#84).
- `docker compose down -v` removes every volume the stacks create. Stalwart's generated configuration lives in a temporary filesystem instead of a new anonymous volume per container (#87).
- A refused send or delete is `502` with the mail server's reason, and a refused send gives its quota back (#53).
- When the mail server can no longer report changes, the feed records a `resync` event and continues (#75).
- The event sweep continues past an inbox that fails (#54).
- `inbai init` is safe to rerun: it replaces an API key Stalwart refuses after `down -v`, keeps the retention period, writes `config.json` atomically, and prints the container logs on a timeout (#69).
- Large messages are read instead of failing on a truncated response (#64).
- `inbai mcp serve` renews its client-credential token (#55).
- IMAP mode selects the mailbox before searching, parses responses strictly, and names the account and step when a login fails (#63, #80).
- `inbai message reply` usage shows flags before arguments (#57).
- With several `inbaid` replicas, a webhook delivery is no longer claimed and posted twice when another replica finished it during the claim, and a late result from a sender whose lease ended no longer marks a delivered webhook as failed (#100).
- Without a database, send-quota counters are pruned once their window has passed and idempotency keys after 24 hours, so a long-running `inbaid` no longer grows without bound (#91).

### Added

- `textTruncated` on a message whose body was cut at 1 MiB (#79).
- `GET /v1/webhooks` and `DELETE /v1/webhooks/{id}`. An agent may hold 10 webhooks per inbox (#72).
- MCP `list_messages` and `search_messages` take a `cursor` and return `next` (#74).
- `GET /v1/events?latest=true` (#56).
- `existing` in the bulk-generate result, which `inbai inbox generate` reports (#81, #82).
- `INBAI_AUTHSERV_ID` for IMAP mode (#76).
- `INBAI_IMAP_SECURITY`, `INBAI_SMTP_SECURITY`, `INBAI_ALLOW_PLAINTEXT_AUTH`, and `INBAI_IMAP_TLS_INSECURE` (#77).
- `inbai init --api-url` sets the `inbaid` address later commands use. A rerun keeps it (#87).
- `POST /v1/agents/{name}/resume` and `inbai agent resume <name>` let an operator undo a suspension (#93).

### Project

- CI runs the PostgreSQL-backed tests on every pull request, and `main` merges through a merge queue (#89, #96).
- ADR 0011 records that operators authenticate with a static token, replacing that part of ADR 0006 (#90).
- `mailbackend.InboxSpec` no longer carries Stalwart's domain and role ids; the Stalwart backend owns them (#94).

## v0.1.0-alpha.3 (2026-11-24)

Pre-alpha release.

- Mail sent through the Stalwart backend is filed in the sender's `Sent` mailbox, marked read, instead of as a draft in `Inbox`. It falls back to `Drafts`, then `Inbox`, only if `Sent` does not exist. Existing installs do not need to run `inbai init` again.
- `message list` and `message search` return only received mail from `Inbox`. Sending to yourself no longer shows two copies.
- Sending to another recipient no longer adds an outbound message to the sender's event feed.

## v0.1.0-alpha.2 (2026-11-24)

Pre-alpha release.

- `inbai init --domain <name>` starts a local PostgreSQL and Stalwart stack in Docker, bootstraps it, and writes the config. It needs no environment variables and no repository clone.
- Local Docker mode binds loopback-only ports (`8443`, `2525`, `5870`, `5433`, `8080`). `--public` binds `25`, `587`, and `443` on all interfaces.
- `inbai init` generates an operator token and stores it, with the database URL, in `config.json` (mode `0600`). `inbaid serve` and `inbai` read both from there. `INBAI_OPERATOR_TOKEN` and `INBAI_DATABASE_URL` still override them.
- The README has an install section, and the install, quickstart, and agent guides match the published release.

## v0.1.0-alpha.1 (2026-11-24)

Pre-alpha release.

- Operator CLI (`inbai`) and control-plane server (`inbaid`) published for macOS, Linux, and Windows, and via Homebrew (`brew install impakta-io/tap/inbai`).
- Stalwart JMAP integration: `init`, `domain add`, `domain relay`, `doctor`, inbox create/list/delete/generate, sender allowlists, per-inbox disk storage quotas, message send/list/search/get/reply/delete, and attachment upload/download.
- OAuth 2.1 client credentials, per-inbox grants (`read`, `send`, `reply`, `delete`, `manage`, `inbox:provision`), `inbai login`, audit log, retention sweeps, and send/rate quotas.
- Streamable HTTP MCP (`/mcp`) and stdio MCP (`inbai mcp serve`) with untrusted external-content markers.
- PostgreSQL-backed durable state, `FOR UPDATE SKIP LOCKED` job queue, event feed, signed webhooks (with private-address SSRF protection), Stalwart ingest hint, hard-bounce suppression, metrics, and `inbai backup`/`restore`.
- Generic IMAP/SMTP `MailBackend` (`INBAI_MAIL=imap`), framework examples, and `tools/load`.
