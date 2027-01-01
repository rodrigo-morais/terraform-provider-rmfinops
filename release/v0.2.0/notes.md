This package provides the Linux AMD64 Terraform plugin for controller 0.2.x and REST v1. It manages definitions, registrations, settings and policies through the controller. Authorization, manual holds and actual cloud operations remain in the controller.

Use the [packed filesystem mirror](https://github.com/rodrigo-morais/terraform-provider-rmfinops/blob/v0.2.0/release/README.md#terraform-filesystem-mirror) with the ZIP intact. This prerelease is distributed on GitHub only.

**Upgrades** · Save Terraform state securely and back up the matching controller database. Upgrade the controller first. Registration state schemas 0–2 migrate to 3, and policy and legacy template schemas migrate from 0 to 1. Review the [configuration changes](https://github.com/rodrigo-morais/terraform-provider-rmfinops/blob/v0.2.0/CHANGELOG.md) and refreshed plan. For rollback, restore the previous provider, state, controller and database together.

**Verification scope** · Offline Terraform tests cover ownership conflicts, import, state upgrades, manual holds and an empty second plan. No live cloud account was used.

### Verify before use

Download `terraform-provider-rmfinops_0.2.0_linux_amd64.zip`, `terraform-provider-rmfinops_0.2.0_SHA256SUMS`, `terraform-provider-rmfinops_0.2.0_SHA256SUMS.sig` and `rm-finops-release.asc`. Follow the [verification instructions](https://github.com/rodrigo-morais/terraform-provider-rmfinops/blob/v0.2.0/release/README.md). The detached OpenPGP signature covers the SHA-256 manifest.

Project signing fingerprint · `C75D1C2C671B3163F03B9D4097A82824AE43C8BB`
