# Command line

```sh
hclaro [flags]
```

| Flag | Meaning |
| --- | --- |
| `--path DIR` | Terraform/OpenTofu project directory (default `.`). |
| `--engine terraform\|tofu` | Choose the engine. Terraform is preferred when both are on `PATH`. |
| `--port N` | Loopback port (default: an available port). |
| `--no-browser` | Print the URL instead of opening a browser. |
| `--hub` | Open the [Workspace Hub](../guides/workspace-hub.md); the current directory is not read unless `--path` is given. |
| `--review-plan FILE` | Open the output of `terraform show -json <planfile>` or `tofu show -json <planfile>` for [read-only review](../guides/plans-and-apply.md#review-a-plan-made-elsewhere). No project or engine is needed and nothing can be applied; cannot be combined with `--hub`, `--path` or `--export-history`. |
| `--no-hub-execution` | Keep Hub workspaces read-only: plans, applies and imports run only for the launch project. (`--experimental-hub-execution` is still accepted and does nothing.) |
| `--strict-local` | Disable features that send data to third parties: [cost estimation](../guides/cost-estimation.md), AI requests sent by Hclaro, provider version checks and the update check. |
| `--no-update-check` | Do not look up whether a newer Hclaro release exists (one request a day to `api.github.com`, no user data). Also `HCLARO_NO_UPDATE_CHECK=1`. See [Update](../GETTING_STARTED.md#update-go-back-and-back-up). |
| `--claude-path FILE`, `--codex-path FILE` | Executables for [AI assistance](../guides/ai-assistance.md) (default: `claude` and `codex` on `PATH`). |
| `--tflint-path FILE`, `--trivy-path FILE`, `--checkov-path FILE` | Executables for the optional [scanner cards](../guides/scanners.md) (default: `tflint`, `trivy` and `checkov` on `PATH`). |
| `--export-history FILE` | Write the redacted [operation history](../guides/history-and-git.md#operation-history) to a new `.json` or `.md` file and exit. |
| `--version`, `--help` | Print the version or usage and exit. |

Exit codes: 0 success, help or version; 1 startup failure; 2 invalid arguments. `hclaro --help` is the authoritative list.

## `hclaro ci`

```sh
hclaro ci --plan FILE [--format markdown|html|json] [--output FILE] [--path DIR] [--engine terraform|tofu]
```

Writes a redacted plan report and exits. It starts no server, makes no network call and never applies. Details: [Plan review in CI](../guides/ci-plan-review.md).

| Flag | Meaning |
| --- | --- |
| `--plan FILE` | Required. Output of `show -json <planfile>`, or a saved binary plan (same engine and version, initialized directory). |
| `--format` | `markdown` (default), `html` or `json` ([schema](ci-json-schema.md)). |
| `--output FILE` | Write to a new file instead of stdout; an existing file, a symlink or a path inside `.git` or `.terraform` is refused. |
| `--path DIR` | Project directory (default `.`): where a binary plan is converted and where `--strict` reads `.hclaro/policy.json`. |
| `--strict` | Exit 4 on an invalid policy file or a blocking `destructiveLimit` the plan exceeds. Does nothing unless the policy has a `destructiveLimit` with severity `block`. Not related to `--strict-local`. |
| `--engine terraform\|tofu` | Engine that reads a binary plan; it does not validate JSON input. |

Exit codes: 0 report written (including plans with deletes), 1 internal error, 2 invalid arguments, 3 invalid or unsupported plan, 4 `--strict` policy failure (invalid `.hclaro/policy.json`, or a blocking `destructiveLimit` exceeded; the report is still written). `hclaro ci --help` is the authoritative list.

## Opening a project

Hclaro inspects only the selected directory; it never searches parent directories. Terraform is preferred when both CLIs are on `PATH`. The port is dynamically allocated unless supplied. The browser opens automatically; if it does not, use the printed URL. Exit codes: 0 success/help/version, 1 startup failure, 2 invalid arguments.

Launch runs only `version -json`, `workspace show`, and `show -json`. It never runs init (init runs only from a Hub project page after you confirm it; see [Initialize a project](../guides/workspace-hub.md#initialize-a-project)), plan, refresh, apply, destroy, import, replace, or state modifications. A plan runs only when you confirm it in the UI (see [Plans](../guides/plans-and-apply.md#plans)). Hclaro never runs `terraform import`/`tofu import`; imports use import blocks and a reviewed plan (see [Import](../guides/import-and-replace.md#import)). Reading state can contact the configured remote backend and load installed provider plugins. Use an initialized project and your existing credentials/environment; Hclaro does not resolve or store credentials itself.

The UI displays **one recorded snapshot**, not live provider inventory or drift detection. Browsing, searching, filtering, sorting, and opening details read process memory. Use **Read again** in the context bar (or restart Hclaro) to inspect the folder and reread state after an external change, such as running `init` in a terminal; it runs no init, plan or refresh and is unavailable while an operation runs. Inherited `TF_CLI_ARGS` settings are accepted only when they contain `-no-color`; other injected flags fail explicitly because they can redirect raw output or alter reads. `TF_DATA_DIR`, `TF_WORKSPACE`, CLI configuration, and credential settings are inherited. `TF_LOG*` and update checks are disabled for child reads to prevent secret-bearing log files and update telemetry.

The private URL contains a random launch credential in its **fragment**, which is removed by the app before API use. Keep that URL private. The browser stores the credential in sessionStorage for reloads; state is never placed in localStorage. Only display preferences (theme, density, grouping, editor, sidebar mode) and the details-drawer width use localStorage. A stopped/restarted server requires its new URL.
