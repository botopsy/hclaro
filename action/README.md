# hclaro-action

Installs a verified [hclaro](https://github.com/botopsy/hclaro) release and summarizes a Terraform/OpenTofu plan with `hclaro ci`. It can keep one pull-request comment up to date. Nothing is applied. It needs an hclaro release that has `hclaro ci`; 1.1.1 and earlier do not.

```yaml
- uses: botopsy/hclaro-action@<commit SHA of the release> # v1.0.0
  with:
    version: 1.2.0        # exact hclaro release; "latest" is not supported
    plan: plan.json
    comment: 'true'
    github-token: ${{ secrets.GITHUB_TOKEN }}
```

`strict: 'true'` passes `--strict` to `hclaro ci` (exit 4 on an invalid `.hclaro/policy.json` or a blocking `destructiveLimit` the plan exceeds). The report and comment are still posted, then the job fails. It needs an hclaro release that includes `--strict`, reads the policy from the checked-out repository (use a trusted checkout, not a PR's own), and cannot be combined with `report`.

To link the detailed HTML report from the comment, build it with a second `hclaro ci --format html --output ...` run, upload it with `actions/upload-artifact` using `archive: false` (version 7 or later) and `path: report.html`, and pass that step's `artifact-url` output as `html-report-url`. Without `archive: false` the artifact is a zip and the link downloads it; with it the link opens the report in the browser. Opening it needs access to the repository. The action does not upload anything itself.

The download is checked against the release checksums and its build attestation before it runs. Pin this action by commit SHA. For pull requests from forks use the two-workflow flow in the examples (`examples/`) and the guide [Plan review in pull requests](https://github.com/botopsy/hclaro/blob/master/docs/guides/ci-github-action.md).

This directory is mirrored from `action/` in `botopsy/hclaro`; send changes there.
