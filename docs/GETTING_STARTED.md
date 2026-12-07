# Getting started with hclaro

This guide takes you from a clean machine to hclaro showing one of your Terraform or OpenTofu projects. hclaro is published by BotOpsy and needs real-world testing: read [Status, testing and limitations](reference/limitations.md) first.

## 1. Requirements

- macOS, Linux or Windows. Release archives exist for macOS arm64/amd64, Linux amd64/arm64 and Windows amd64; every package is run natively in CI before a release, and the test suite runs on macOS arm64, Linux amd64 and Windows amd64.
- **Linux install not yet tried by hand.** The install steps below work as described on macOS and Windows. The Linux archives are built and run in CI, but nobody has installed Hclaro on a Linux machine yet with the script, Homebrew or an archive, so report anything that differs.
- Terraform **1.5–1.17** or OpenTofu **1.6–1.13** on `PATH`. Hclaro uses your installed engine; it does not download one.
- An initialized project (`terraform init` / `tofu init` already run), or use Hclaro's guided init from the Workspace Hub.
- A browser on the same machine. Hclaro listens only on `127.0.0.1`.

## 2. Install

### Option 0: install script

macOS and Linux (and Windows from Git Bash): `curl -fsSL https://get.hclaro.dev | sh`. Windows: the same command from Git Bash (or MSYS2/Cygwin); native PowerShell is not supported by the script, use the archive in Option A. It checks the archive's sha256 against the release checksums before installing and stops on a mismatch. `HCLARO_VERSION=v<version>` pins a release, `INSTALL_DIR=<absolute folder>` chooses the folder (default `/usr/local/bin`, or `$HOME/.local/bin` on Windows). The script asks for `sudo` only when `INSTALL_DIR` is not writable; it never edits `PATH` and runs only `hclaro --version`. Uninstall by deleting the binary (see [Uninstall and clean up](#uninstall-and-clean-up)). Always write the full `https://`. To install again or to upgrade, run the same command: it installs the newest published release.

### Option A: download a release binary

1. Download the archive for your platform and `hclaro_<version>_checksums.txt` from [GitHub Releases](https://github.com/botopsy/hclaro/releases).
2. Verify it:

   ```sh
   shasum -a 256 -c hclaro_<version>_checksums.txt --ignore-missing   # macOS
   sha256sum -c hclaro_<version>_checksums.txt --ignore-missing       # Linux
   ```

   On Windows: `Get-FileHash .\hclaro_<version>_windows_amd64.zip -Algorithm SHA256` and compare with the checksums file.
   The checksums file comes from the same release page as the archive, so a match shows that the download is complete and unchanged, not who published it. To check the publisher, use the GitHub CLI: `gh attestation verify <archive> -R botopsy/hclaro` checks that the file was built by hclaro's release workflow from a tagged commit.
3. Extract it and put `hclaro` (`hclaro.exe`) in a folder on your `PATH` that only your user can write:

   ```sh
   mkdir -p ~/.local/bin && tar -xzf hclaro_<version>_<os>_<arch>.tar.gz -C ~/.local/bin hclaro
   # if needed, add to ~/.zshrc or ~/.bashrc:  export PATH="$HOME/.local/bin:$PATH"
   ```

   On Windows (PowerShell): `Expand-Archive .\hclaro_<version>_windows_amd64.zip $env:LOCALAPPDATA\Programs\hclaro`, then add that folder to your user `Path` in **Settings → System → About → Advanced system settings → Environment Variables** (user variables, not system). Avoid folders that other users or installers can write to, and do not run Hclaro as root or Administrator.
4. Release binaries are **not code-signed or notarized**: Apple and Microsoft have not checked them, and the warnings below are expected. Allow only the one binary whose checksum (and ideally attestation) you verified. Never turn off Gatekeeper (`spctl --master-disable`) or SmartScreen for the whole system.
   - **macOS.** If you downloaded the archive with a browser, the first `hclaro` run is blocked ("Apple could not verify…"). Open **System Settings → Privacy & Security**, click **Open Anyway** next to the hclaro message, confirm, and run it again. Or, in a terminal, remove the download flag from that one file only: `xattr -d com.apple.quarantine ~/.local/bin/hclaro`. Archives fetched with `curl` carry no such flag and are not blocked.
   - **Windows.** SmartScreen may show **Windows protected your PC**; choose **More info → Run anyway**. Or, before extracting, unblock just that archive in PowerShell: `Unblock-File .\hclaro_<version>_windows_amd64.zip`.
   - On macOS you can avoid the warning by installing from source instead (Option B, or `brew install botopsy/tap/hclaro`): a binary you build yourself is not flagged as downloaded.
5. Check it: `hclaro --version`.

### Option A2: Homebrew (macOS; Linux not yet tried)

```sh
brew install botopsy/tap/hclaro
hclaro --version
```

Homebrew downloads the release archive for your platform (macOS, or Linux, which is not yet tried; Apple silicon/arm64 or Intel/amd64) and checks its pinned SHA-256, which comes from the release's checksums file. The binary is unsigned like any release binary but Homebrew does not flag it as downloaded, so Gatekeeper does not block it. Upgrade with `brew upgrade hclaro`; the formula is updated after each release, so it can lag a new GitHub release briefly.

### Option B: build from source

Requires Go 1.26+ and Make. Node.js (22.12+, 24 recommended) and npm are needed only to rebuild the web UI.

```sh
git clone https://github.com/botopsy/hclaro.git
cd hclaro
make binary          # uses the committed UI bundle; no Node needed
./bin/hclaro --version
```

To rebuild the UI as well: `make install && make build`. To run the checks: `make test && make lint`.

## 3. Try it without real infrastructure

From a source checkout, the demo uses a fake engine and synthetic state; nothing contacts a cloud, provider, backend or real Terraform installation. It shows the UI, not that your real setup works:

```sh
make demo       # one synthetic project with 316 resources
make demo-hub   # Workspace Hub with synthetic projects and workspaces
```

`make demo-hub` opens three synthetic projects (a Terraform project with `default`, `dev` and `prod` workspaces, an OpenTofu project and an uninitialized one) and two comparison roots for [Compare workspaces](guides/workspace-comparison.md). The demo keeps its history in `.cache/demo/config` and its registry in `.cache/hub-demo`, never in your real configuration folder. Do not put the fake executable it builds on your normal `PATH`. Demos need a source checkout (Go 1.26+ and Make); release binaries do not include them.

Open the private URL printed in the terminal. Ctrl+C stops the server.

## 4. Open your own project

```sh
cd path/to/your/terraform-root
hclaro
```

Hclaro reads the folder with `version -json`, `workspace show` and `show -json` only, then opens your browser on a private URL such as `http://127.0.0.1:<port>/#session=…`. Keep that URL private: it contains the session credential. Other ways to start:

```sh
hclaro --path ./infrastructure/prod   # another folder
hclaro --engine tofu                  # choose the engine when both are installed
hclaro --hub                          # Workspace Hub; the current folder is not read
hclaro --no-browser                   # print the URL instead of opening a browser
hclaro --strict-local                 # disable third-party features (cost estimation)
hclaro --no-update-check              # never look up newer releases (also HCLARO_NO_UPDATE_CHECK=1)
```

Reading state can contact your configured backend and load provider plugins, using your existing credentials and environment. Nothing else runs until you ask for it in the UI: plans, drift scans, graphs, discovery scans, init, workspace commands, imports and applies each show what they will do and wait for your confirmation.

## 5. Find your way around

The sidebar shows the current **project** and **workspace** at the top, then the project's views, **Plan & analyze**, **Manage**, and Git, Tools and Settings at the bottom. [Resource Explorer and navigation](guides/resource-explorer.md#navigation) describes each entry; the [documentation index](README.md) lists every guide.

## Troubleshooting

| Problem | What to do |
| --- | --- |
| "An IaC engine is needed" | Install Terraform or OpenTofu on `PATH`, or pass `--engine`, then restart. |
| "Initialize this workspace first" | Run `init` yourself, or use **Initialize…** on the project's Hub page, then **Read again**. |
| "Rejected or expired credentials" | With an execution profile that names an AWS profile, open the AWS state badge in the header and choose **Sign in with AWS (SSO)** (IAM Identity Center profiles) or run the terminal command it shows, then **Verify identity**. Otherwise sign in again in a terminal (for example `aws sso login`). Then **Read again** or **Try again**. |
| "Could not reach the backend or a provider" | Check network, VPN or proxy, then try again. |
| "Needs init" although `.terraform` exists | Providers or modules are missing or the lockfile changed: run init again from the Hub project page or in a terminal. |
| State or workspaces unavailable, no reason given | Check credentials, SSO session, VPN and backend in your terminal. Hclaro withholds raw CLI errors because they can contain secrets; it only recognizes common credential, network and init messages. |
| Blank page or "session" error | Open the newest URL printed by the running `hclaro`; each start creates a new one. |
| Port in use | Omit `--port`, or choose another. |
| Plan unavailable | The Plans view says why (for example a remote execution backend). Hclaro plans and applies only locally executed workspaces. |

More cases: [Troubleshooting](reference/troubleshooting.md).

## Update, go back and back up

**Checking for a new version.** Hclaro looks once a day for a newer release: one request to `api.github.com` that sends no project or user data. When one exists, a notice appears bottom right (**Hclaro <version> is available**) with a **What's new** link to the release notes and a copyable `brew upgrade botopsy/tap/hclaro` command. Dismissing it hides that version only; the next release shows it again. Nothing is downloaded or installed for you. The check never runs under `--strict-local`, and you can turn it off with `--no-update-check` or `HCLARO_NO_UPDATE_CHECK=1`. A failed lookup is retried after ten minutes and never blocks anything. To check by hand, compare `hclaro --version` with the latest release on [GitHub Releases](https://github.com/botopsy/hclaro/releases), and read the changelog in its notes.

**Updating.** Quit every running Hclaro first, then use the channel you installed with:

- **Homebrew:** `brew upgrade botopsy/tap/hclaro`. The tap is updated after each release, so it can lag a new GitHub release briefly.
- **Install script:** run the same `curl -fsSL https://get.hclaro.dev | sh` again (add `HCLARO_VERSION=v<version>` for a specific release).
- **Archive:** repeat steps 1–3 of Option A with the new archive, replacing the old binary.
- **Source:** `git pull`, then `make binary`.

Then run `hclaro --version` to confirm.

- **Go back:** install the older release the same way (for example `HCLARO_VERSION=v<version>` with the script, or the older archive). An older Hclaro opens configuration files written by a newer one read-only and never overwrites them; [config-compatibility.md](config-compatibility.md#upgrading-and-going-back) explains how to restore a backup or start fresh.
- **Back up:** quit Hclaro and copy its configuration folder (see below). It holds no credentials or state, but it does list folder paths, resource addresses and profile names: keep the copy private.

## Uninstall and clean up

1. Delete the `hclaro` binary.
2. Delete Hclaro's configuration folder, which holds the Hub project registry (`projects.json`), execution profiles (`profiles.json`), operation history (`history.json`) and cost-estimate aggregates. Its location is your OS user configuration directory plus `hclaro`: `~/Library/Application Support/hclaro` on macOS, `~/.config/hclaro` on Linux (or `$XDG_CONFIG_HOME/hclaro`), `%AppData%\hclaro` on Windows. `HCLARO_CONFIG_DIR` overrides it.
3. Hclaro writes nothing else outside your projects except short-lived private temporary folders for saved plans and cost inputs, which it removes; leftovers from a crash are cleaned on the next start or by the OS.

Projects themselves are only changed by actions you confirmed (init, workspace commands, an import file, an apply).
