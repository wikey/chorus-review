# Chorus Review

Chorus Review brings one or more models into a planning review. You decide
which sources to share and how to act on the findings. Chorus records those
decisions and can produce a planning handoff. It does not implement the work.
If you use a coding agent, start with the
[agent operating instructions](docs/agent-operating-instructions.md).

## Choose and verify the archive

The release targets Debian 13 on amd64 and native macOS 27 on arm64. Consult the
release notes for the tested archive identities, client/model combinations,
observed outcomes, and gaps. A platform build is not a live provider test.
Other Linux distributions, Intel Macs, and Windows are not verified here.
WSL 2 x64 is not independently verified. If you try the Linux archive there,
use Linux-native clients and keep the bundle and run data on the Linux filesystem.

Download the archive and its checksum from the same release. Use
`sha256sum ARCHIVE.tar.gz` on Debian or `shasum -a 256 ARCHIVE.tar.gz` on macOS,
substituting the actual archive name. Compare the whole digest to the published
value before extracting. Extract to a new directory, not over an existing bundle.
From the extracted root run:

```sh
./bin/chorus-review --version
./bin/chorus-review verify-bundle
```

Compare the reported version and commit to the release notes. Verification
checks the bundle's declared members, not the identity of the publisher. Keep
the whole bundle together. You can move an unused bundle and run both checks at
its new location. Using the binary does not require Go or a source checkout.

## Configure a review

Chorus does not install inference clients. You can use any client that can
launch as configured and call Chorus's submission tool over MCP stdio. The
project actively tests this workflow with Pi (using the bundled adapter) and
Claude Code. Check the release notes for which routes were tested live. Install
your chosen client and its prerequisites, then sign in directly with that client.

To set up Chorus, place the extracted bundle where you want to keep it. The
bundle includes the compiled Go executable at `bin/chorus-review` and the files
it needs alongside it. Keep them together. Then copy the example configuration
files out of the bundle into your user configuration directory and edit those
copies. The examples do not include live routes or credentials for your account.

Copy the example YAML files from `share/chorus-review/config/user-config-seed/`,
keeping any existing files. On Debian use `$XDG_CONFIG_HOME/chorus-review/`
(or `$HOME/.config/chorus-review/` when `XDG_CONFIG_HOME` is unset). On macOS use
`$HOME/Library/Application Support/chorus-review/`. Copy the example prompts from
`share/chorus-review/prompts/user-config-seed/` into its `prompts/` subdirectory.
If you are setting up a new configuration, copy `config-template.yaml` to
`config.yaml` there and set `storage_root` to a clean absolute path.

Register the locally installed clients and map the selected profile's aliases
in the user target catalog. The starter target catalog is empty. Read
`docs/configuration-reference.md` in the matching source checkout and inspect
the complete target chain, including fallback.
Do not replace a working catalog or turn on a route merely to try a command.

Use `share/chorus-review/examples/review-bundle.yaml` as a template. Set the
source base directory and list only documents you intend to share. That example
is not the input for the controlled offline fixture. With a valid user catalog
and your own Review Bundle, a readiness review can start with the following
command. Replace the example path with the absolute path to your Review Bundle.

```sh
./bin/chorus-review sing --profile aria --focus implementation-readiness \
  --review-bundle /absolute/path/to/review-bundle.yaml
```

`sing` writes run data to your configured storage. It can immediately launch
clients, use your configured authentication, send selected source to providers,
and incur charges or consume subscription usage. A later `cue` can do the same.
Chorus has no provider spend cap or usage-based billing enforcement. Follow the
[agent operating instructions](docs/agent-operating-instructions.md) for
inspection, recovery and answering a pending decision.

## Upgrade and keep evidence

Extract the new bundle beside the old one. Verify the new bundle, then choose
it for new runs. Preserve the original verified bundle and its path for active
runs. Back up your user configuration and run storage. Do not overwrite either
with the new release's example files. Before retiring an older bundle, check
the release notes for which older bundles and run formats the new version supports.

`listen` inspects a run or verified archive without advancing it. Exported run
archives retain exact, unredacted source, model, operator, and evidence bytes.
Restrict access and inspect them before sharing. Archives are for read-only
inspection, not restoring or resuming a run. Fork restoration is deferred.

## Get help or report a security issue

For ordinary problems, use the
[issue tracker](https://github.com/wikey/chorus-review/issues). Include the
release version and commit, platform, command, and a sanitized diagnostic.
Support is best effort. Do not attach unredacted archives, credentials, or
private planning documents. For a security issue, open the repository's
[Security tab](https://github.com/wikey/chorus-review/security), select
**Advisories**, then choose **Report a vulnerability** to report privately.
Do not open a public issue about a vulnerability.

## Source and notices

See [LICENSE](LICENSE) and [COPYRIGHTS](COPYRIGHTS). Use the source archive
identified in the release notes or check out the exact commit reported by
`--version` from the [source repository](https://github.com/wikey/chorus-review).
`docs/developer-guide.md` in that checkout gives the Go build and bundle-staging
procedure. Use the
release's recorded toolchain and platform settings for a rebuild. The release
notes distinguish verified members, rebuild results, and unverified comparisons.
