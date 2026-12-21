# Plan review in CI (`hclaro ci`)

`hclaro ci` turns a plan into a redacted report (Markdown, HTML or JSON) without starting the UI. It is meant for pipelines and pull requests. It reads a plan you already made. It never plans, applies, refreshes or changes state, starts no server or browser, asks nothing and makes **no network call**.

This page covers the command only. The GitHub Action (`botopsy/hclaro-action`, developed in `action/`) installs a verified hclaro and runs `hclaro ci`; it can keep one pull-request comment up to date, see [Plan review in pull requests](ci-github-action.md).

## Usage

```sh
hclaro ci --plan <file> [--format markdown|html|json] [--output <file>] [--path <dir>] [--engine terraform|tofu] [--strict]
```

| Flag | Meaning |
| --- | --- |
| `--plan FILE` | Required. The plan to summarize: the output of `show -json <planfile>`, or a saved binary plan. |
| `--format` | `markdown` (default), `html` or `json`. |
| `--output FILE` | Write the report to a new file instead of stdout. An existing file or a symlink is refused, as is a path inside a `.git` or `.terraform` directory. The directory must exist; the file is created owner-only. |
| `--path DIR` | Project directory (default `.`): where a binary plan is read and where `--strict` finds `.hclaro/policy.json`. |
| `--strict` | Apply the policy gate, see [Exit codes](#exit-codes). Not related to `--strict-local`. |
| `--engine terraform\|tofu` | Engine executable used to read a binary plan. Has no effect on JSON input. |

`hclaro ci --help` is the authoritative list. Positional arguments are refused; use `--plan`.

## Inputs

**JSON (portable, recommended in CI).** Produce it where the plan was made:

```sh
terraform plan -out=tfplan
terraform show -json tfplan > plan.json     # or: tofu show -json tfplan > plan.json
hclaro ci --plan plan.json --format markdown >> "$GITHUB_STEP_SUMMARY"
```

JSON needs no engine and no project directory, so it can be reviewed on any machine.

**Binary plan.** A file written by `plan -out` (it starts with a zip header) is accepted too and is converted with the engine's read-only `show -json`. A binary plan can only be read by the same engine and version that made it, with its providers, from the directory that was initialized for it:

```sh
hclaro ci --plan /abs/path/tfplan --path ./infra --engine tofu
```

If any of that is missing, the command exits 3 with a fixed message and does not print engine output. Use JSON when the review runs somewhere other than where the plan was made.

The format is detected from the content, not the file name. The file must be a regular file of at most 64 MiB.

### What is accepted

The JSON is validated by the same parser as `--review-plan` ([Review a plan made elsewhere](plans-and-apply.md#review-a-plan-made-elsewhere)): plan format 1.x and a `terraform_version` inside stable Terraform 1.5-1.17 or OpenTofu 1.6-1.13. A state document or any other JSON is refused. The plan document does not say which engine made it, so a version supported by either engine is accepted; `--engine` does not check that the plan came from that engine.

## Reports

All formats are built from the same redacted review, so they agree.

- **Markdown**: a status line (review required, no destructive changes, no changes, or incomplete plan), summary, a needs-attention list (deletes, replaces, forgets and unsupported actions), changes grouped by action (including imports) with collapsed attribute tables, changed outputs, and banners for incomplete plans and unsupported actions. Plan-derived text is escaped. Suited to a step summary or a comment.
- **HTML**: one self-contained, Hclaro-branded file with the same status as a banner (inline CSS and SVG, light and dark themes, no JavaScript, web fonts, external images or links). Open it in a browser or keep it as a build artifact. Hclaro uploads nothing.
- **JSON**: schema `hclaro.ci/v1`, additive-only; see [the schema](../reference/ci-json-schema.md).

Reports are capped (300 changes, 25 attribute rows per resource, 1,000 in total, 1 MiB for HTML and JSON). Whatever is left out is stated in the report ("N more" lines, or the `truncated` counts in JSON). The Markdown report is also held to 60,000 bytes so it fits in a GitHub comment. Use the HTML file for large plans.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | The plan was analyzed and the report written. **This includes plans that delete or replace resources**; `ci` does not judge the plan. `--help` also exits 0. |
| 1 | Internal error, interruption, or the report could not be rendered or written. |
| 2 | Invalid arguments: missing `--plan`, unknown `--format` or `--engine`, a positional argument, a missing or non-regular plan file, a `--path` that is not a directory (binary plans), or an `--output` that is refused. |
| 3 | The plan is invalid or unsupported: not a plan, a state document, over 64 MiB, unsupported format or engine version, or a binary plan that could not be converted. |
| 4 | Only with `--strict`: `.hclaro/policy.json` in `--path` is invalid, or its `destructiveLimit` rule has severity `block` and the plan deletes, replaces or forgets more objects than `max`. The report is still written. Other policy rules need Git, cloud or context facts a headless run lacks, so they are not evaluated. |

The policy is read from the checked-out tree, so a pull request can edit it. Run the gate from a trusted checkout (the base branch's `.hclaro/policy.json`) if forks or untrusted authors can open PRs. `--strict` also requires `--path` to be an existing directory.

Without `--strict`, no exit code signals "destructive plan". To gate on other risks, read `summary` and `attention` in the JSON report yourself. These codes apply to `hclaro ci` only; the other commands keep their own.

## Security and redaction

- Only the redacted review is rendered. Sensitive attributes and outputs show no value, hash or length, and a value Hclaro cannot prove safe is treated as sensitive, as in the UI.
- Redaction relies on the plan's `sensitive` markers plus name and shape heuristics, so a secret that is not marked sensitive, has an ordinary name and does not look random can still appear. Treat reports as internal, like the plan itself.
- Control and bidi characters are stripped from plan-derived text, so a plan cannot inject terminal escapes into a CI log.
- Errors use fixed wording. Engine output and plan content are never echoed.
- The raw plan JSON is held in memory only. The only thing written is the report, and only to the `--output` path you give.
- A binary plan is read through an allowlisted `show` call with an argument array. No other engine command runs, and no state is read or changed.
- Plan files can contain plaintext secrets. Do not upload the plan as an artifact; upload the report.

## Troubleshooting

See [CI plan review](../reference/troubleshooting.md#ci-plan-review-hclaro-ci) for messages and fixes, and [limitations](../reference/limitations.md) for what is not supported.
