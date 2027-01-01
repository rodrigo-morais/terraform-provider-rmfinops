This Linux AMD64 provider prerelease pairs with RM FinOps Controller **v0.2.0** over REST v1. It is distributed on GitHub through a packed Terraform filesystem mirror.

### Changes

- Use the optional `inventory` object on `rmfinops_registration` to discover current and future resources, including paginated and multi-location lists.
- Select service-wide protection by default within inventory, or set `protect_all = false` for observation only. Exempt individual resource IDs explicitly. The controller still requires separate control authorization.
- Read the configured inventory through `rmfinops_registration`. Inspect the last known IDs, exceptions, scan time and completeness through `rmfinops_registration_status`.

### Upgrade

Back up Terraform state before upgrading. Registration schema 4 preserves the scope of existing registrations from schemas 0–3. Adding inventory is opt-in. Changing an immutable protection target plans replacement. Review the [configuration guide](https://github.com/rodrigo-morais/terraform-provider-rmfinops/blob/v0.3.0/README.md#automatic-discovery-and-protection-scope) and plan before applying. For rollback, restore the previous provider and compatible state together.

### Verification

Offline Terraform tests exercise the same inventory request format for all 343 built-in IDs and a user-defined ID using a REST fixture. A separate test uses the non-demo controller with synthetic inventory. No live cloud accounts were tested. Service capabilities and permissions still determine actual coverage.

Download the Linux AMD64 ZIP, the SHA-256 manifest, its detached OpenPGP signature and the public key. Follow the [verification and mirror instructions](https://github.com/rodrigo-morais/terraform-provider-rmfinops/blob/v0.3.0/release/README.md).

Project signing fingerprint · `C75D1C2C671B3163F03B9D4097A82824AE43C8BB`
