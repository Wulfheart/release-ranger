#!/bin/bash
set -euo pipefail

# Run from the repository root on macOS with the three release binaries.

tag=${1:?Expected a release tag}
assets=${2:?Expected the release assets directory}
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT

lipo -create "$assets/rer-macos-amd64-$tag" "$assets/rer-macos-arm64-$tag" -output "$stage/rer"
chmod 755 "$stage/rer"
archs=$(lipo -archs "$stage/rer")
[[ $archs == *x86_64* && $archs == *arm64* ]]
codesign --verify --all-architectures "$stage/rer"
"$stage/rer" version | grep -F -- "$tag"
pkgbuild --root "$stage" --install-location /usr/local/bin \
  --identifier com.github.wulfheart.release-ranger --version "${tag#v}" \
  "$assets/rer-macos-universal-$tag.pkg"

pkgutil --expand-full "$assets/rer-macos-universal-$tag.pkg" "$stage/expanded"
cmp "$stage/rer" "$stage/expanded/Payload/rer"

config="$PWD/.github/nfpm.yml"
cd "$assets"
file "rer-linux-$tag" | grep -E 'ELF 64-bit.*x86-64'
install -m 755 "rer-linux-$tag" rer
export RER_VERSION=${tag#v}
for format in deb rpm; do
  go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.49.2 package \
    --config "$config" --packager "$format" --target "rer-linux-amd64-$tag.$format"
done
COPYFILE_DISABLE=1 tar -czf "rer-linux-amd64-$tag.tar.gz" rer
# macOS ships bsdtar, which also reads Debian and RPM archives.
tar -xOf "rer-linux-amd64-$tag.deb" data.tar.gz | tar -xOf - ./usr/bin/rer | cmp - rer
tar -xOf "rer-linux-amd64-$tag.rpm" ./usr/bin/rer | cmp - rer
tar -xOf "rer-linux-amd64-$tag.tar.gz" rer | cmp - rer
shasum -a 256 "rer-macos-universal-$tag.pkg" "rer-linux-amd64-$tag".{deb,rpm,tar.gz} \
  "rer-macos-arm64-$tag" "rer-macos-amd64-$tag" "rer-linux-$tag" > SHA256SUMS
shasum -a 256 -c SHA256SUMS
