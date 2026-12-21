# Plan review in pull requests (GitHub Action)

The Action in [`action/`](../../action/action.yml) installs a verified hclaro (checksum and Sigstore attestation), runs [`hclaro ci`](ci-plan-review.md) on a plan you already made and keeps **one** comment on the pull request up to date. It needs an hclaro release that has `hclaro ci`; 1.1.1 and earlier do not. It never plans, applies or touches state. The full report is also written to the job summary.

It is published as [`botopsy/hclaro-action`](https://github.com/botopsy/hclaro-action); the examples pin v1.0.0 by commit SHA. Pin the Action by commit SHA, like every other action.

## Inputs

| Input | Meaning |
| --- | --- |
| `version` | Required. Exact hclaro release such as `1.2.0`. `latest` is refused. |
| `plan` | Plan to review (`show -json` output or a saved binary plan). |
| `report` | A prebuilt report file. hclaro is then neither installed nor run (fork-safe flow). |
| `format` | `markdown` (default), `html` or `json`. Only Markdown is posted as a comment. |
| `comment` | `true` to post or update the pull request comment. |
| `strict` | `true` passes `--strict` to [`hclaro ci`](ci-plan-review.md#exit-codes). The report and comment are still posted, then the job fails. Not allowed with `report`. Default `false`. |
| `html-report-url` | Optional `https` link to the HTML report, added to the comment. See [Linking the HTML report](#linking-the-html-report). |
| `github-token` | Token for the comment step only. Use `${{ github.token }}`. |
| `pr-number` | Pull request number, for runs that are not a `pull_request` event (the `workflow_run` job). Digits only. |
| `fail-on-comment-error` | `true` fails the job when the comment cannot be posted. Default: a warning. |

The comment is found by its first line, `<!-- hclaro-plan-review -->`, **and** its author `github-actions[bot]`. A user who pastes the marker cannot redirect the update. Use the default `github.token`: a personal access token posts as another user, so every run would create a new comment. Nothing is ever deleted. A body over 65,000 characters is cut at a section heading and points to the job summary.

## Linking the HTML report

The Action uploads nothing. To link the HTML report from the comment, run `hclaro ci --format html --output report.html` after the Action has installed hclaro, upload the file with `actions/upload-artifact` (version 7 or later) using `path: report.html` and `archive: false`, and pass the step's `artifact-url` output as `html-report-url` to the step that comments. With `archive: false` the link opens the report in the browser; without it the link downloads a zip. Opening it needs access to the repository.

## Same-repository pull requests

[`action/examples/same-repo-pr.yml`](../../action/examples/same-repo-pr.yml): one job with

```yaml
permissions:
  contents: read
  pull-requests: write
```

Those two are the minimum. Inside the Action, `github-token` reaches only the last step, which runs no hclaro code; the install step gets the job token separately so `gh` can verify the release attestation. The write permission is job-wide, though, so your own plan steps in this job run with it. Use this workflow only for code you trust, or use the fork-safe pair below, which keeps write access out of the job that plans.

## Pull requests from forks

A fork's `pull_request` run gets a read-only token and no secrets, so it cannot comment. It also cannot plan against a real backend, because the backend credentials are secrets. Use `-backend=false` or a plan that needs no credentials, or do not review fork pull requests. Use two workflows:

1. [`fork-safe-build.yml`](../../action/examples/fork-safe-build.yml) runs on `pull_request` with `contents: read`, plans, runs `hclaro ci` and uploads **only** the report.
2. [`fork-safe-comment.yml`](../../action/examples/fork-safe-comment.yml) runs on `workflow_run` from the default branch with `actions: read` and `pull-requests: write`. It downloads the report and posts it. It checks out nothing and executes nothing from the pull request. The comment job accepts only a single `report.md` and takes the pull request number from GitHub (the one open PR matching the run's fork branch and commit), never from the artifact; it fails if there is not exactly one.

The report is written by the fork's own workflow, so treat its text as untrusted: it can contain any Markdown, including links and mentions. That is the reason the comment job has no other power.

## Never do this

- **Never use `pull_request_target` together with a checkout or build of the pull request's code.** It runs with secrets and a write token, so a fork can run its own code with them.
- Never grant `contents: write`, `id-token: write` or other extra permissions to the job that runs plan or `hclaro ci`. In the fork-safe pair that job also has no `pull-requests: write`.
- Never pass `github-token` to a step that runs pull request code.
- Never upload the plan or its JSON as an artifact; it can hold plaintext secrets. Upload the report.
- Never run apply from these workflows.

`action/test/examples_test.sh` checks the examples: valid YAML, every action pinned by SHA, no `pull_request_target`, no checkout in the comment workflow, and `actionlint` when installed.
