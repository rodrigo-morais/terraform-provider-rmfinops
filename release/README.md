# Verify the Linux AMD64 prerelease

Download the four project assets from [v0.3.0](https://github.com/rodrigo-morais/terraform-provider-rmfinops/releases/tag/v0.3.0) into an empty directory. GitHub also lists source archives. Those are outside the signed binary manifest.

- `terraform-provider-rmfinops_0.3.0_linux_amd64.zip`
- `terraform-provider-rmfinops_0.3.0_SHA256SUMS`
- `terraform-provider-rmfinops_0.3.0_SHA256SUMS.sig`
- `rm-finops-release.asc`

Confirm the project key fingerprint through a trusted channel before verification. A key downloaded alongside an archive cannot establish identity by itself.

`C75D1C2C671B3163F03B9D4097A82824AE43C8BB`

From the download directory, run the following in a Linux environment with GnuPG and GNU coreutils. It uses a temporary keyring, requires a valid signature from that fingerprint and checks the exact archive name. It does not execute the binary.

```sh
(
  set -eu
  export GNUPGHOME="$(mktemp -d)"
  trap 'rm -rf "$GNUPGHOME"' EXIT
  sums=terraform-provider-rmfinops_0.3.0_SHA256SUMS
  archive=terraform-provider-rmfinops_0.3.0_linux_amd64.zip
  gpg --batch --dearmor --output "$GNUPGHOME/key.gpg" rm-finops-release.asc
  gpgv --status-fd 1 --keyring "$GNUPGHOME/key.gpg" "$sums.sig" "$sums" > "$GNUPGHOME/status"
  grep -qF '[GNUPG:] VALIDSIG C75D1C2C671B3163F03B9D4097A82824AE43C8BB ' "$GNUPGHOME/status"
  sha256sum "$archive" > "$GNUPGHOME/expected"
  cmp "$GNUPGHOME/expected" "$sums"
  echo "Verified $archive"
)
```

## Terraform filesystem mirror

After verification, keep the ZIP packed. The root below is an example of a dedicated mirror directory. The fully qualified address is the provider identity. Terraform can resolve it offline.

```text
/absolute/path/to/mirror/
└── registry.terraform.io/rodrigo-morais/rmfinops/
    └── terraform-provider-rmfinops_0.3.0_linux_amd64.zip
```

In a dedicated Terraform CLI configuration, replace the example root with your absolute path. This example allows only this plugin and contains no direct download fallback.

```hcl
provider_installation {
  filesystem_mirror {
    path    = "/absolute/path/to/mirror"
    include = ["registry.terraform.io/rodrigo-morais/rmfinops"]
  }
}
```

Point `TF_CLI_CONFIG_FILE` at that file for the intended workspace. The [example](../examples/local/main.tf) pins the matching source and version. Keep credentials outside the configuration. Back up state and read the [upgrade notes](../CHANGELOG.md) before changing an existing workspace.

## Reproduce the tagged package

Use the repository root at `v0.3.0` without an existing `dist` directory. The Docker build fetches pinned inputs. Packaging and verification run without network access.

```sh
mkdir -m 0755 dist
docker build --platform linux/amd64 --target release --output type=local,dest=dist .
docker run --rm --network none --read-only --tmpfs /tmp:exec --cap-drop=ALL \
  --security-opt=no-new-privileges -v "$PWD:/src:ro" -v "$PWD/dist:/dist:ro" \
  golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e \
  sh /src/release/verify.sh v0.3.0
```

The verifier checks the signed manifest against the rebuild, the archive contents, the license, the Linux AMD64 executable and its version output. Run it on AMD64 or with AMD64 emulation enabled.

## Maintainers

Update `VERSION` and the matching version references before building. Run the package test in an isolated container against the candidate. Keep the signing key offline. Commit only the public key, versioned notes, SHA-256 manifest and its detached signature under `release/`. The signing key and passphrase must stay out of version control and CI.

An explicitly pushed version tag starts the prerelease process. The workflow requires the test job, an exact tag match, a verified project signature and a reproducible build. The publication job compares each downloaded asset with the local build. A release performs no installation, registry publication or deployment.

To recover from a workflow failure before publication, run **Verify** from **main** and supply the existing version tag in `publish_tag`. Both jobs check out that tag. The retry uses the current workflow to repeat the full test suite and verify the same signed assets. It cannot replace an existing release. Leave the field blank for verification alone.
