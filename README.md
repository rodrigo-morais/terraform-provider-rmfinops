# Terraform provider for RM FinOps Controller

Manage controller configuration through its versioned REST API. Terraform can own service definitions, accounts, registrations, policies and settings. The controller owns monitoring, control authorization, incidents and temporary holds. Workloads access their cloud providers directly. The provider connects only to the controller.

**[Linux AMD64 prerelease v0.3.0](https://github.com/rodrigo-morais/terraform-provider-rmfinops/releases/tag/v0.3.0)** · [Verify the download](release/README.md) · [Example](examples/local/main.tf) · [Acceptance test](tests/acceptance.py) · [Upgrade notes](CHANGELOG.md)

## Configure the connection

Set `RM_FINOPS_CONTROLLER_URL` to the controller origin and `RM_FINOPS_CONTROLLER_API_TOKEN` to an expiring token authorized for Terraform in **Access**. Use HTTPS for a remote origin. HTTP is accepted only on loopback. Grant the narrowest applicable scope. Account and service registry operations require a global administrator. Keep the token out of configuration and shell history.

The local example uses a filesystem mirror. Supply an entitlement end date via `TF_VAR_eligibility_until` in YYYY-MM-DD format. The example enrolls a seeded service and a synthetic user-defined service against a demo controller. Its credential references are simulation identifiers. [Local configuration](examples/local/main.tf) · [Custom enrollment](examples/local/custom.tf) · [Service definition](examples/local/service.json)

## Service registry

The controller's registry contains 343 seeded service definitions and accepts user-defined services in the same format. Use `rmfinops_service` to manage a Terraform-owned definition. The controller validates it, assigns ownership and returns the computed `version`. Use a registration to enroll a workload.

The controller dashboard also supports guided creation without JSON or Terraform. The provider can manage the same compact format. `composition = 1` enables reusable settings. An object such as `{"$use":"input.text"}` inherits a required text input. Additional fields must have distinct names. During write, refresh and import the provider preserves the exact authored settings returned in `sourceDefinition`. The catalog reads the materialized `definition`. Existing inline declarations continue to work.

In [the local example](examples/local/service.json), `freeLimitReview.limits` declares the monthly write allowance once. The measurement uses `"allowance": {"limitId": "writes"}`. The ID refers to a limit within the same service. Its unit and period must match the meter. Limits and eligibility inherit `freeLimitReview.source` unless they cite another source. Stored inline allowances remain readable. Use references when submitting an updated definition.

```hcl
locals {
  definition = file("${path.module}/service.json")
}

resource "rmfinops_service" "example" {
  id              = jsondecode(local.definition).id
  definition_json = local.definition
}
```

Use a Terraform token for a global administrator and reference credentials by name. Terraform stores the complete JSON in state. Import a Terraform-owned service by ID. Updating or deleting a service requires its current revision and fails while a workload references it.

The [local service example](examples/local/service.json) uses execution version 2. Declare the service outcome, requests, reviewed limits and any additional evidence. The controller supplies mandatory checks for built-in and custom services alike. Keep shared request fields in `sharedRequest` and reference reviewed terms with `allowance.limitId`. Terraform reads the controller’s computed `effectiveExecution` metadata separately and preserves the submitted definition.

The example's `writes` meter only needs a `sum` step. Its workspace and monthly period already determine which readings belong together. To partition readings further, use an explicit `group` step in the meter pipeline with keys from the same request, followed by reductions that yield a single quantity. The controller rejects new `groupBy` instructions.

The example gets its monthly calendar from the reviewed allowance. Its only measurement request supplies the period, observation time and workspace identity. If you add another measurement request, name the clock sources explicitly in `reset.sourceRequest` and `freshness.observedRequest`. The controller checks response identity and applies the shortest applicable freshness limit.

The example uses `selectorRefs` to reuse a JSON path across control operations. Each operation reads its own response. The restore rule `releaseOn: ["renewal-confirmed"]` requires proof of renewal in addition to the controller's hold and ownership checks.

Use the read-only `rmfinops_catalog` data source to browse the registry. The optional `cloud_provider` filter narrows the returned entries. Each entry describes its offer, input declarations, measurement and control policy. `usage` identifies measured services, eligibility-only features and services that require verified evidence before enrollment. Each meter includes its period and allowance type. A fixed allowance is available as `allowance_exact` and also as `allowance` when it is a whole number within the Terraform integer range. The controller verifies dynamic allowances during observation.

Credential input names belong to the service definition. Use the same keys in `rmfinops_registration.inputs` that the requests reference in `credentialRef`. Each catalog input exposes a computed `account_binding` field. A value of `monitor` or `control` identifies an available linked-account default. For `explicit`, supply a separate reference when the operation needs it. Other inputs have an empty binding. The controller checks the references and requires separate authorization for control actions.

## Resources and data sources

Each name below is available as both a resource and a read-only data source. Look up an existing object by `id`. A read does not transfer ownership.

| Name | Key fields | Purpose |
|---|---|---|
| `rmfinops_account` | `id`, `cloud_provider`, optional `project`, `monitor_ref`, `control_ref` and `label` | Group registrations and share references |
| `rmfinops_template` | `id`, `cloud_provider`, `service`, `name`, `connector`, `period`, `scope`, `auth`, `expires` and `metrics` | Manage an existing legacy connector |
| `rmfinops_registration` | `id`, `template_id`, account scope and service-defined `inputs` | Enroll a workload against a service ID and declare its entitlement |
| `rmfinops_policy` | `id`, `mode`, `limit_percent`, `fail_closed` and optional `manual_recovery` | Apply an inherited rule in monitor, dry-run or enforce mode. The controller resolves the strictest applicable rules |
| `rmfinops_settings` | `id = "global"` and controller-wide runtime settings | Manage scheduler, observation, notification and forecast settings. Transfer ownership before importing the singleton. Removing it from Terraform preserves the running settings. |

## Workload enrollment and status

Set `template_id` to the service ID and look up its input declarations in `rmfinops_catalog.services`. Supply the declared keys in `inputs`. Use `jsonencode` for structured values and named references for credentials. Set `account_id` to link a controller account, or provide standalone scope through `account` or a declared `inputs.account`. When a linked service requires `inputs.account`, supply its linked ID in both places. Use `offer_kind`, `offer_evidence` and `eligibility_until` to record the applicable entitlement. Set `require_full_coverage` on a policy when coverage is a condition for normal use.

Use `rmfinops_registration_status` to read the controller's last observation for an exact registration ID, including one owned by the dashboard. Inspect `evidence`, `stale`, `warnings` and `holds` before interpreting usage. `usage_percent_exact`, `forecast_percent_exact` and each meter's `used_exact`, `allowance_exact`, `remaining_exact`, `committed_exact` and `forecast_exact` preserve the controller's decimal or fraction strings. Legacy integer attributes are populated only when the exact values are whole numbers within the Terraform integer range. An unmetered feature reports eligibility.

Terraform retains data source results in state. Protect that state as operational data. Use the dashboard for the manual review, approval and release of temporary restrictions.

Use `global` or a colon-delimited path in provider, account, project, service and registration order for policy scope. A registration’s computed `scope` gives its full path. The optional `restriction_target` identifies a resource if the service supports restrictions. Authorize and release controls separately in the controller.

### Automatic discovery and protection scope

**Provider 0.3.0 with controller 0.2.0.** Add an optional `inventory` object to a registry-backed `rmfinops_registration`. Existing registrations keep their scope when upgraded. The same object works for seeded and user-defined services. A global Terraform administrator can manage it on a non-demo controller. Omit the legacy `discovery` flag and the single-resource `restriction_target`.

For example, this fragment reads the `items` array, extracts each row’s `metadata.name` and follows a cursor.

```hcl
inventory = {
  url        = "https://directory.example.invalid/resources"
  rows       = "items"
  key        = "metadata.name"
  pagination = "cursor"
  next       = "paging.next"
  parameter  = "after"
  exceptions = ["maintenance"]
}
```

The example uses a synthetic URL. The [full offline test configuration](tests/testdata/inventory.tf) also shows multi-location discovery and the two read-only data sources. Use an approved HTTPS location and keep secrets out of Terraform. The controller discovers current and future resources without another apply. `protect_all` defaults to true within the object. This requests protection for every discovered member except the exact IDs in `exceptions`, which defaults to an empty list. Exceptions can still consume a shared allowance. Set `protect_all = false` for observation only. The controller checks service capabilities, credentials, evidence and separate control approval. A successful apply alone grants no permission to restrict or restore resources.

| Discovery option | How to configure it |
| --- | --- |
| Single page | Omit pagination. The default is `none`. |
| Next page URL | Set `pagination = "next-link"` and supply the response field `next`. |
| Cursor | Supply `next` and the query `parameter`. Leave the cursor out of the initial URL. |
| Identity | Set `basename = true` to take the final path segment. When measurement needs a resource ID, supply a `resource_pattern` containing one `{target}`. Use the same pattern for a declared `inputs.resourceId`. |
| Multiple locations | Include `{region}` in `url`. Set `location_url`, `location_method` (GET or POST), `locations` and `location_key`. Qualify exceptions as `location\|identifier`. The measurement pattern can include `{region}`. |
| Location filters and signing | Pair `location_status` with comma-separated `included_statuses`. Pair `location_service` with `location_region` when signing is needed. `location_token` is the response field path for pagination. |

The `rmfinops_registration` data source returns these same settings. The `rmfinops_registration_status` data source reports `inventory_targets` (last known IDs), `inventory_exempt` (configured exceptions), `inventory_checked` (Unix seconds, null before the first scan) and `inventory_complete`. Treat incomplete results as uncertain even when the previous IDs remain visible. Inspect `warnings` and `control_ready` separately. Discovered membership changes do not rewrite the registration.

An exception edit updates the registration with its current revision. Changing the immutable protection target plans replacement, including switching between protection and observation. Review replacement plans before applying. Active holds can prevent either operation.

### Authorize automatic collection

1. Apply the service definition and any linked account before planning the registration. Use the same Terraform token for the registration preview and apply so the preview binds to Terraform ownership.
2. Save the final registration draft as `registration-preview.json`. Use the REST field names `id`, `templateId`, `account` or `accountId`, `label`, `inputs`, `eligibilityUntil`, `offerKind` and `offerEvidence`. Include `monitorRef`, `controlRef` and `controlTarget` when configured. For inventory, include `inventory` using the [controller field names](client/generated.go), including `resourcePattern`, `basename`, `pagination`, `next`, `parameter` and `exceptions`. Use the defaults shown above, empty strings for unused paths and false for `basename`. Set `controlTarget` to `@inventory` for protection or an empty string for observation. Set `version` to zero for a new registration or the current controller revision for an update. Use credential reference identifiers in the draft.
3. Before planning and applying the registration, request a preview and record its returned `fingerprint`.

   ```sh
   printf 'Authorization: Bearer %s\n' "$RM_FINOPS_CONTROLLER_API_TOKEN" |
     curl --fail-with-body --silent --show-error --header @- \
       --header 'X-RM-Owner: terraform' --header 'Content-Type: application/json' \
       --data-binary @registration-preview.json \
       "${RM_FINOPS_CONTROLLER_URL%/}/api/v1/preview-registration"
   ```

4. Bind the read credential to the preview fingerprint and the approved HTTPS origin in the controller’s secret resolver. The approval digest is SHA-256 of the fingerprint, a newline and the exact origin. The [example](examples/local/service.json) maps workspace identity, plan, usage, reservations, period and observation time to registered response selectors.
5. Plan and apply the same draft. The controller queries the source during enrollment and on each scheduled check. If native proof is incomplete it can consult an independently approved HTTPS source. Missing proof or conflicting responses block enrollment. Review `rmfinops_registration_status` after the first scheduled check. A changed scope or revision requires a new approval.

### Legacy configuration

The provider upgrades existing Terraform state during refresh. Keep legacy enrollment arguments in the current template’s `inputs` map. For example, a legacy template may declare `resourceId` and comma-separated `publisherIdentities`. Use `rmfinops_template` to read or manage an installed legacy connector. Retired controller IDs stay reserved.

Custom metrics have `id`, `label`, `query`, `unit` and a positive `allowance`. Use `read_path` and `observed_path` for REST measurements. Supply `stop_path`, `resume_path`, `inspect_path`, `state_path`, distinct active and blocked values, the control scope and method for a reversible webhook. HTTPS origins and credential material live in the operator’s secret store. Terraform state can contain every argument. Never embed credentials in a query or body.

## Ownership and drift

Transfer an existing app-owned account, registration or policy explicitly in the controller before importing it. Import by controller ID and review the plan. The provider checks the owner on refresh and sends a revision with changes and deletions. The controller rejects stale revisions and changes to held registry enrollments. Release a hold through the controller when its recovery conditions are satisfied.

```mermaid
sequenceDiagram
  participant TF as Terraform
  participant Provider
  participant Controller
  TF->>Provider: Read or plan configuration
  Provider->>Controller: GET /api/v1/registrations/{id}
  Controller-->>Provider: Configuration, owner and revision
  TF->>Provider: Apply approved configuration
  Provider->>Controller: PUT with previous revision
  Controller-->>Provider: Canonical configuration or conflict
  Provider-->>TF: Updated configuration state or diagnostic
```

## Local checks and CI

Run the Docker `checks` target for formatting, vet, race tests, registration input fuzzing and advisory checks.

For paired acceptance, use a local controller Git worktree with the compatible REST v1 and service registry changes. From the provider worktree, set `controller_worktree` to its absolute path and run the following commands. The snapshot comparison fails the run if the worktrees use different REST contracts.

```sh
set -eu
controller_worktree=/absolute/path/to/controller-worktree
cmp client/generated.go "$controller_worktree/client/generated.go"
docker build --target checks -t local/provider:checks .
docker build -t local/provider:pair .
docker build -t local/controller:pair "$controller_worktree"
docker build --target base -t local/controller:inventory-tests "$controller_worktree"
docker build --target inventory-pair \
  --build-context controller=docker-image://local/controller:inventory-tests \
  --build-context provider=docker-image://local/provider:pair \
  -f tests/acceptance.Dockerfile tests
docker build \
  --build-context controller=docker-image://local/controller:pair \
  --build-context provider=docker-image://local/provider:pair \
  --build-context provider-checks=docker-image://local/provider:checks \
  --build-context examples=./examples \
  -f tests/acceptance.Dockerfile tests
```

All acceptance tests run with Docker networking disabled and disposable state. Image and dependency preparation uses the project's pinned sources. The Terraform CLI is built from verified Go modules and installs the provider from a local filesystem mirror.

The CLI harness compares Terraform catalog results with the registry across all four seeded providers and a custom definition. It covers empty plans, state migration, import, ownership conflict, held registration changes, exact usage status and teardown against a disposable controller in demo mode.

Demo mode rejects inventory by design. The [non-demo integration test](tests/testdata/terraform_inventory_pair_test.go) pairs Terraform with the real controller REST handler, an in-memory store and a synthetic empty inventory. It verifies enrollment, import, exception updates, monitor-only replacement and removal without granting control. The [inventory CLI checks](tests/inventory.py) use the actual registry IDs with a loopback REST fixture. They check payloads, scope transitions, exceptions, import, drift, status and empty second plans independently of provider permissions or cloud availability.

The paired Go test exercises the Terraform Plugin Protocol v6 adapter and controller REST API. It verifies the registry, seeded and user-defined enrollment, exact status, authorization boundaries, ownership, import and hold recovery.

Hosted verification pairs the provider with the pinned controller v0.2.0 commit. A manual verification run can use the `controller_ref` input to test another revision. Release and retry builds always use the pinned commit. A failed checkout, mismatched REST snapshot or failed suite fails the workflow.

## Review order

1. [Local configuration](examples/local/main.tf) and connection settings
2. [Provider entry point](main.go) and [resource schemas](schema.go)
3. [Configuration lifecycle](resource.go), [inventory](inventory.go) and [legacy state migration](migration.go)
4. [Catalog](catalog.go), [live status](registration_status.go), [REST transport](client/client.go) and [generated contract](client/generated.go)
5. [Schema tests](main_test.go), [integration test](tests/acceptance.py) and [workflow](.github/workflows/checks.yml)

[Apache 2.0](LICENSE)
