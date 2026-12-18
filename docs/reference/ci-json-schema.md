# `hclaro ci` JSON report (schema `hclaro.ci/v1`)

`hclaro ci --format json` writes one JSON document describing a redacted plan review. It is built from the same redacted review as the Markdown report and never contains a raw `before` or `after` object of a resource.

## Compatibility rule

Within `hclaro.ci/v1` fields are only added. A field is never removed, renamed, retyped or given a different meaning; a change like that gets a new schema name (`hclaro.ci/v2`). Consumers must ignore fields they do not know. Check `schema` before reading anything else.

## Shape

```json
{
  "schema": "hclaro.ci/v1",
  "tool": "hclaro",
  "engineVersion": "1.9.8",
  "planTime": "2026-01-02T03:04:05Z",
  "file": "plan.json",
  "summary": { "added": 0, "changed": 0, "destroyed": 0, "replaced": 0, "forgotten": 0,
               "imports": 0, "unsupported": 0, "deferred": 0, "incomplete": false },
  "attention": [ { "action": "replace", "address": "aws_instance.web", "deposed": false, "forcedBy": ["ami"] } ],
  "changes": [ { "...": "plan.Change fields", "attributes": [ { "path": "ami", "before": "ami-1", "after": "ami-2", "kind": "changed", "forcesReplacement": true } ] } ],
  "outputs": [ { "name": "url", "actions": ["create"], "action": "create", "before": null, "after": "https://example.test" } ],
  "warnings": [],
  "truncated": { "attention": 0, "changes": 0, "attributes": 0, "outputs": 0, "warnings": 0 }
}
```

- `engineVersion`: Terraform or OpenTofu version that produced the plan. `planTime` and `file` are omitted when empty.
- `summary`: counts by action. `incomplete` is true when the engine reported the plan errored or incomplete (it cannot be applied). `unsupported` counts changes with an action combination Hclaro does not recognize; treat them as destructive.
- `attention`: high-risk changes (deletes, replaces, unsupported actions), sorted by address then action. `forcedBy` lists up to five attribute paths that force a replacement. `deposed` and `forcedBy` are omitted when empty or false.
- `changes`: every change except `no-op`. Each entry uses the same JSON keys as the Hclaro UI/API change model (`id`, `address`, `previousAddress`, `module`, `mode`, `type`, `name`, `index`, `provider`, `deposed`, `actions`, `action`, `reason`, `importing`, `attributeChanges`), plus:
  - `attributes`: rows with the same keys as the API attribute model (`path`, `before`, `after`, `kind`, `unknown`, `sensitive`, `forcesReplacement`).
  - `attributesOmitted`: rows left out by the per-resource or whole-report row cap (omitted when 0).
  - `attributesTruncated`: true when the engine output itself was truncated.
  - `valueTruncated` (on an attribute or output): the value was over the size limit and is `null`.
- `outputs`: changed outputs sorted by name; same keys as the API output model.
- `warnings`: engine and Hclaro warnings, as plain text.
- `truncated`: how many items each cap left out. All five counts are always present; a non-zero count means the list is incomplete.

Order is deterministic: `changes` are grouped delete, replace, unsupported, forget, update, create, read, then sorted by address and deposed key. Object keys inside values are sorted. The same input produces the same bytes.

## Values and redaction

- Values come only from the already-redacted attribute rows. A `sensitive: true` attribute or output has `before` and `after` equal to `null`: no value, hash or length.
- `unknown: true` means the value is not known until apply; `after` is `null`. Unknown is not the same as an empty value.
- Control characters and Unicode format characters (bidi overrides, zero-width marks) are removed from every string. Strings are cut at 120 characters (with a trailing `…`), addresses and paths at 300.
- A value over 2,000 bytes of JSON, or nested deeper than 12 levels, is replaced by `null` with `valueTruncated: true`.

## Limits

| Limit | Value |
| --- | --- |
| Changes listed | 300 |
| Attribute rows per resource | 25 |
| Attribute rows in the whole report | 1,000 |
| Attention rows | 50 |
| Output rows | 100 |
| Warnings | 20 |
| Whole document (indented) | 1 MiB |

When the document would exceed 1 MiB, changes are dropped from the end of the order above (reads and creates before deletes) at a whole-resource boundary, counted in `truncated.changes`. The output is always valid JSON.
