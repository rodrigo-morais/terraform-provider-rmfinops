# Changelog

## 0.3.0 · GitHub prerelease

Compatible with controller 0.2.0 and REST v1. The controller version stays the same. Back up state before upgrading and review the plan before applying.

- Configure automatic discovery on `rmfinops_registration` using [inventory](README.md#automatic-discovery-and-protection-scope). Choose service-wide protection or observation and declare exact exceptions. Read the configuration through the registration data source and the latest discovery results through `rmfinops_registration_status`.
- Registration schema 4 upgrades state from schemas 0 through 3 with inventory disabled. Existing single-resource registrations retain their scope. Changes to immutable protection targets require replacement. The controller continues to enforce ownership, revisions, approvals and holds.

## 0.2.0 · GitHub prerelease

The Linux AMD64 package includes a versioned executable and the project license. A detached OpenPGP signature authenticates the SHA-256 manifest. See the [verification instructions](release/README.md).

Pair provider 0.2.x with controller 0.2.x and REST v1. Back up both systems and upgrade the controller first. Registration schema 3 upgrades existing state from schemas 0, 1 and 2. Policy and legacy template state each upgrade from schema 0 to 1.

Move the old registration arguments into the `inputs` map in your configuration. For a schema 0 registration, the [historical template](legacy-registration-template.json) maps `bucket` to `resourceId` and `token_id` to `controlTarget`. For schema 1, use the [migration guide](README.md) and check input names in the catalog. Keep the existing registration ID. Review the refreshed plan and existing approval fingerprints before applying any changes.

Use `rmfinops_service` for registry definitions and `rmfinops_catalog` for seeded and user-defined service metadata. Use `rmfinops_registration_status` to inspect evidence and exact usage quantities by registration ID. Legacy connector configuration remains available through `rmfinops_template`. Writes require a dedicated Terraform grant.

## 0.1.0 · local prototype

R2-specific registration and policy resources.
