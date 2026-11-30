# Resource Explorer and navigation

Browse the recorded state of a workspace.

## Explorer

- Resource table with 50-row pages, address sorting, and composable provider/type/mode/module filters.
- Hierarchical modules with direct resource counts; data sources remain distinct from managed resources.
- Inspector with canonical address, provider source, module, instance key, nested JSON, and copy actions.
- Overview with resource, data source, child-module and provider counts and distribution by type.
- Light/dark/system themes, compact density, and flat/module grouping. Cmd/Ctrl+K focuses resource search; arrow keys navigate resource buttons; Escape closes details. Tab and native disclosure controls navigate modules and JSON.
- **Redacted values.** Values the server redacts show as hidden in the inspector. **Reveal** (the eye icon) fetches exactly one hidden value on your explicit click: the server reads state again, returns that value only (never cached, logged, stored, exported or sent to AI), limits reveals to 10 per minute, and the browser drops the value on **Hide**, closing the inspector, navigation or after the page was hidden for five minutes. A copied value is on your clipboard. Workspaces opened through the Hub support reveal; the project opened from the terminal does not. See [SECURITY.md](../../SECURITY.md).

## Navigation

The sidebar follows the usual order of work: the **project switcher** and the Terraform/OpenTofu **workspace** on top, then the project's **Overview**, **Resources**, **Modules** and **Providers**; **Plan & analyze** (Plans, Drift detection, Dependency graph, Compare); **Manage** (Import & discovery, Operations, History); and **Git**, **Tools** and **Settings** at the bottom. Project, workspace and Git branch are shown separately and never stand in for each other; the workspace of the project opened from the terminal is shown but not switchable, because Hclaro never selects a CLI workspace for you.

- **Import & discovery** opens two separate workflows, **Import existing** and **Discover cloud resources**, one click apart, and reopens the one you used last in the tab.
- Items that do not apply are disabled with the reason as their tooltip, for example the workflows of a read-only Hub workspace.
- Switching project never runs a command. If the switch would discard a replacement selection or an import prepared from discovery in this tab, Hclaro asks first.
- **Collapse sidebar** keeps an icon-only rail with labels on hover and keyboard focus (Escape hides them); the choice is saved with the display preferences. Below 900 px the sidebar is a drawer opened from the menu button and closed with Escape, the close button or a click outside.

## Open in cloud console

The inspector, the Graph node panel (for a node with one recorded instance) and an expanded Plan Review row (for an object already in state, not a create or import) show **Open in AWS Console**, **Open in Google Cloud Console** or **Open in Azure Portal** when Hclaro can build the link. The link opens in your browser with the resource ID and its region, project or subscription in it, in whatever session your browser already has; Hclaro does not sign in or switch accounts.

- **AWS:** about 20 common types (EC2, S3, RDS, Lambda, IAM roles, VPC, subnets, security groups, load balancers, EKS, ECS, ECR, DynamoDB, SQS, SNS, CloudWatch log groups, Route 53, CloudFront, KMS, Secrets Manager, SSM parameters); any other AWS type with an `arn` gets a link marked "generic". China and GovCloud use their own console hosts, taken from the ARN or region.
- **Google Cloud:** about 16 common types (Compute Engine instances, disks, networks, subnetworks and firewalls, Cloud Storage, Cloud SQL, GKE, Cloud Functions, Cloud Run, Pub/Sub, service accounts, Secret Manager, Cloud DNS, BigQuery datasets). It needs the resource's `project`; other types get no link.
- **Azure:** every `azurerm_*` resource whose `id` is an Azure resource ID opens in the public Azure Portal. If the workspace was opened with an execution profile that names an Azure tenant, the link opens in that tenant (also for a plan made under that profile); otherwise it uses the portal's default tenant. Hclaro does not run `az` to look the tenant up. Sovereign-cloud portals (Azure US Government, China) are not detected.
- The server builds each link from the already-redacted attributes. If a needed value is hidden or missing, there is no link.
- Turn all of them off in **Settings › Console links**. They are also never offered when Hclaro starts with `--strict-local`.

## Providers

- Each provider card shows its **locked version** from `.terraform.lock.hcl` and, after you run Tools > Providers, its configuration constraint. If the lock does not meet that constraint the card says to run `init -upgrade` (Hclaro never runs it). An unreadable lockfile shows "Lockfile could not be read".
- Each card's **Check for updates** (off until you turn on Settings > Provider version checks) looks up the latest stable version on the public registry and shows how far behind the lock is. It sends only provider source names, never runs by itself, skips private sources and is unavailable with `--strict-local`.
