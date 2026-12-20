# ADR M37 — CI mode for plan review

Status: accepted. ADR-3 (renderer) and ADR-6 (exit codes) are implemented on master by M37-01 and M37-03; the rest is planned in `tasks/M37/README.md`.

## ADR-1 Reuse `extplan.Parse` as the CI input gate
One validation and redaction path serves the UI's external review and CI: format 1.x, engine version range via `tfpolicy.Supported`, state-vs-plan refusal, `state.MaxBytes`. Rejected: a CI-specific parser (duplicate logic, divergent redaction).

Consequences:
- **Wording.** `RefusalError` messages are written for the browser upload ("Upload the output of `show -json <planfile>`"). CI keeps the stable `RefusalError.Code` and prints CLI wording for it (for example "this file is a state document, not a plan"); it must not print the upload instructions. A code with no CLI text falls back to a neutral sentence, never the browser text.
- **Engine check is version-only.** `extplan.Parse` accepts a plan when either Terraform or OpenTofu supports its `terraform_version`, because the document does not say which engine made it. `--engine` selects the executable that reads a binary plan; it does not validate a plan, and a Terraform-only version is accepted with `--engine tofu`. This is documented in the CI guide and limitations. Tightening it needs an engine hint in the plan document and is out of scope.

## ADR-2 Binary plans go through `engine.ShowPlan`, then the same gate
Plan files are engine-internal; reading them needs the same engine and version, providers and an initialized directory. The existing allowlisted adapter (argument arrays, timeout, env policy) runs `show -json`. **Its output is passed to `extplan.Parse` exactly like JSON input**, never straight to `plan.Parse`, so the size cap, format check, engine range and state-vs-plan refusal apply to both paths. Rejected: reading the zip/protobuf ourselves.

Failure mapping for `hclaro ci` (fixed messages, never engine stderr):

| Failure | Exit |
| --- | --- |
| `--plan` missing, unreadable or not a regular file | 2 |
| File over `state.MaxBytes`, or `ShowPlan` output too large | 3 |
| No Terraform/OpenTofu on PATH for a binary plan | 3 |
| `show` fails (wrong engine or version, directory not initialized, providers missing) | 3 |
| `extplan.Parse` refusal | 3 |
| Context cancelled, other internal errors | 1 |

JSON input needs no engine and is the portable path.

## ADR-3 `internal/report` is a pure renderer
Input is the redacted `plan.Review` plus `preflight.Impact`; output is an `io.Writer`. It renders attribute rows already redacted by `plan.Parse`, never `Detail.Before/After`. Formats are separate functions (`Markdown`, `JSON`, `HTML`) selected by a `switch`, not a registry. Every format enforces a byte budget and cuts only on whole rows or resources.

## ADR-4 No network in the hclaro binary for CI
GitHub API use lives in the Action (`gh`). The binary stays offline, keeping `--strict-local` meaning and a testable core.

## ADR-5 Separate repo, composite Action
`botopsy/hclaro-action` is a composite action (bash, `gh`): no Node bundle to vendor or audit, and the main repo's release tags stay clean. It will be prototyped under `action/` in this repository by M37-09 (the directory does not exist yet) and tested with fake `gh`/`curl`.

## ADR-6 Exit codes
0 analyzed, 1 internal error, 2 invalid arguments, 3 invalid or unsupported plan, 4 `--strict` policy failure (M37-13). Without `--strict`, destructive plans exit 0. Applies to `hclaro ci` only; existing exit codes are unchanged.

## ADR-7 Versioned JSON report
`"schema": "hclaro.ci/v1"`, documented, additive-only within v1; a breaking change needs `v2`.
