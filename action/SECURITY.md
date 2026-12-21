# Security policy

## Reporting a vulnerability

Report security problems **privately** with [GitHub private vulnerability reporting](https://github.com/botopsy/hclaro-action/security/advisories/new). Do not open a public issue or pull request for them.

Include the Action version or commit SHA and steps to reproduce with **synthetic** data. Never send real credentials, state, plans or account identifiers. If you believe a secret was exposed, rotate it first.

Problems in hclaro itself can be reported the same way on [botopsy/hclaro](https://github.com/botopsy/hclaro/security/advisories/new). Only the latest release receives security fixes. There is no bug bounty.

## Using the Action safely

Pin it by commit SHA, grant only `contents: read` and `pull-requests: write`, and never combine `pull_request_target` with a checkout of the pull request's code. See the [pull request guide](https://github.com/botopsy/hclaro/blob/master/docs/guides/ci-github-action.md).
