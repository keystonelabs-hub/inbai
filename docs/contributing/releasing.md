Status: current

# Releases

Development builds report `0.0.0-dev`. Published releases are listed in [CHANGELOG.md](../../CHANGELOG.md).

Releases follow semantic versioning:

- A patch release fixes a bug without changing the API.
- A minor release adds behavior that existing callers can ignore.
- A major release changes or removes behavior that callers rely on.

## Before each tag

Do these steps in order. From step 2 on, use the same commit for every step.

1. Check for newer versions of the three images in `cmd/inbai/stack/compose.yaml` and `deploy/compose/compose.yaml`: Stalwart, PostgreSQL, and Caddy. When there is one, change the tag in both files in a pull request of its own, and merge it. The test in step 3 then runs on those versions.
   - PostgreSQL: take the newest `16.N-alpine` tag from the [official image](https://hub.docker.com/_/postgres), and change it in `.github/workflows/ci.yml` too. Stay on 16. A new major version cannot read the data of the old one.
   - Caddy: take the newest `2.N.N` tag from the [official image](https://hub.docker.com/_/caddy).
   - An existing server gets a new PostgreSQL or Caddy only through an inbAI release that names it. So when a new version of one of them fixes something that matters to a server, make a release for it.
2. The release pull request is merged, and CI on `main` is green.
3. Run the real-Stalwart test on the commit you will tag. Use a machine with Docker where ports 25, 8443, 8080 and 8787 are free:

   ```sh
   INBAI_INTEGRATION=1 go test ./test/integration -count=1 -timeout 10m
   ```

   It must print `ok`. A skip is not a pass. Never run it on a machine that runs a real inbAI or another mail server. During the run, port 25 is open on every network interface, so do not run it on a server on the public internet.
4. Sync the docs to the website. In a checkout of the [website repository](https://github.com/keystonelabs-hub/inbai-website), run these from the `handbook` folder:

   ```sh
   node sync.mjs <path to inbai at that commit>
   npm ci
   SITE_URL=https://inbai.org npm run build
   SITE_URL=https://inbai.org npm run check
   ```

   Open the sync pull request. It must be open and green before you start the release. Merge it right after the release is published.
5. Write the commit and both results where the release is tracked. Then start the release.

## Tag and publish

A release is a tag, `vMAJOR.MINOR.PATCH`, plus an entry in [CHANGELOG.md](../../CHANGELOG.md). A release starts from a merged release pull request. A maintainer, or automation acting for a maintainer, then starts `.github/workflows/release.yml` in one of two ways:

- In GitHub, open Actions, then Release, then Run workflow, on `main`. Fill in `version`, such as `v0.1.0-beta.2`, and `dry_run`. `dry_run` is on by default. To pin the commit you tested, fill in `commit` with its full SHA. The run then stops if `main` has moved on. The workflow creates the tag itself, at the checked commit, right before it publishes. A run that stops at a check leaves no tag behind. If a run fails after it created the tag, run it again with the same version: it publishes at the tag that is there. If that run stops because a draft release with the version exists, delete the draft first.
- Push a `v*` tag.

A dry run builds and checks everything, the same as a real run, and publishes nothing: no tag, no GitHub Release, and no Homebrew formula. It prints the tag, the commit, the files with their checksums, the formula, and the release notes in the run log and the run summary. Use a dry run to rehearse a release. The files are not kept after the run.

Before it builds, the workflow stops the release when:

- the run was started on a branch other than `main`, or the tagged commit is not on `main`
- `commit` is filled in and `main` is at another commit
- the version is not `vMAJOR.MINOR.PATCH`, or `vMAJOR.MINOR.PATCH-alpha.N`, `-beta.N` or `-rc.N`
- a GitHub Release with that version exists, or, for Run workflow, the tag exists already at another commit
- `CHANGELOG.md` has no `## <version>` heading, or the section under it is empty
- CI has not passed on a push of the commit to `main`. When that CI run is still queued or running, the workflow waits for it, for up to 30 minutes.

Right before it publishes, and again after, the workflow checks that the tag points at the commit it built. It also checks this before it updates the Homebrew tap.

Only one release runs at a time. A second one waits until the first is done. GitHub keeps one waiting run only, so starting a third cancels the second.

The checks are in `packaging/release/check.sh`, and you can run them from a checkout. Then the workflow:

1. Runs `go test ./...` and the reference and docs checks, in a job of its own that can only read the repository.
2. Builds `inbai` and `inbaid` for macOS (`arm64` and `amd64`), Linux (`amd64` and `arm64`), and Windows (`amd64`) with `CGO_ENABLED=0`, `-trimpath`, and `-ldflags "-s -w -X github.com/keystonelabs-hub/inbai/internal/version.Version=<version>"`.
3. Publishes the archives, `checksums.txt`, and rendered `inbai.rb` formula on a GitHub Release. The release notes are the version's section of `CHANGELOG.md`.
4. Marks versions containing `-` as prereleases.

### One-time setup

The job that builds and publishes runs in a GitHub environment named `release`. A maintainer creates it once, in the repository settings under Environments. Set its deployment branches and tags to **Selected branches and tags**, and add two rules: the branch `main`, and the tag `v*`, because a run started by a tag push runs on the tag. Then only a run on `main` or on a version tag gets the environment and its secret. Required reviewers or a wait timer can be added there. They apply to dry runs too.

Add a tag ruleset for `v*` tags in the repository settings under Rules. Block updates and deletions, so a published tag can't be moved or removed. Run workflow creates the tag with the workflow's own token, and that token can't be on a ruleset's bypass list. So if the ruleset also restricts creations, Run workflow can't publish, unless the bypass list has a GitHub App that creates the tag. A tag pushed on an older commit runs the release workflow of that commit, which may not have these checks. So keep the right to push `v*` tags to the people who release.

## Homebrew tap

When the `HOMEBREW_TAP_TOKEN` secret of the `release` environment has write access to `keystonelabs-hub/homebrew-tap`, the release workflow commits the rendered `Formula/inbai.rb` to that tap automatically. When the secret is missing, the release still publishes, and the run shows a warning that the tap was not updated. To set up the tap once:

1. Create a public GitHub repository named `keystonelabs-hub/homebrew-tap`.
2. Make a fine-grained personal access token with `Contents: Read and write` on `keystonelabs-hub/homebrew-tap` and nothing else.
3. In the settings of `keystonelabs-hub/inbai`, open Environments, then `release`, and add the token there as an environment secret named `HOMEBREW_TAP_TOKEN`. The workflow still works when the token is a repository secret of that name, and uses the environment secret when both exist. To move it, add the environment secret first, and then delete the repository secret.
4. Publish a release (for example `v0.1.0`). Users can then install both binaries with `brew install keystonelabs-hub/tap/inbai`.

`packaging/homebrew/render.sh` renders `Formula/inbai.rb` from a version and `checksums.txt`.

## What beta promises

Beta versions are named `v0.1.0-beta.N`. This is what stays stable from one beta to the next, and what does not.

### Stable during beta

- The `/v1` routes in `api/openapi.yaml`.
- MCP tool names and arguments.
- `inbai` and `inbaid` commands and flags.
- The `INBAI_*` environment variables of `inbaid`.
- The fields of `config.json`.

One of these changes only in a release whose changelog entry has a bold **Upgrade:** line that says what to do.

### Can happen in any release

New routes, new optional fields, new MCP tools, and new commands and flags can appear in any release. Clients should ignore fields they do not know.

For `--json` output of the CLI, the only promise is that fields are only added.

### Experimental

These are outside the promise. They can change or go away between beta versions without an **Upgrade:** line:

- IMAP mode
- sign-in by URL for Claude and ChatGPT
- running several `inbaid` replicas

### Security fixes

Only the newest beta gets security fixes. Upgrade to get a fix.

### Before an upgrade

`inbai upgrade` backs up first; see [Upgrade](../guides/install.md#upgrade). For an upgrade by hand, the backup steps are in the [backup guide](../guides/backup.md).
