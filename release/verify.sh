#!/bin/sh
# Run in the pinned build container without a network or access to private keys.
set -eu
cd "$(dirname "$0")/.."
tag=$1
test "$tag" = "v$(cat VERSION)"
printf '%s\n' "$tag" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$'
sums=terraform-provider-rmfinops_"${tag#v}"_SHA256SUMS
signed=release/"$tag"/"$sums"
trusted=C75D1C2C671B3163F03B9D4097A82824AE43C8BB

GNUPGHOME=$(mktemp -d)
export GNUPGHOME
trap 'rm -rf "$GNUPGHOME"' EXIT
gpg --batch --dearmor --output "$GNUPGHOME/keys.gpg" release/rm-finops-release.asc
gpgv --status-fd 1 --keyring "$GNUPGHOME/keys.gpg" "$signed.sig" "$signed" > "$GNUPGHOME/status"
grep -qF "[GNUPG:] VALIDSIG $trusted " "$GNUPGHOME/status"
cmp "$signed" "/dist/$sums"
python3 -I tests/release.py /dist "$tag"
