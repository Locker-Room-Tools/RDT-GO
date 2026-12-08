#!/bin/sh
set -eu

if [ "$#" -ne 2 ] || ! printf '%s\n' "$1" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$'; then
    printf '%s\n' 'Usage: package-release.sh vMAJOR.MINOR.PATCH output-directory' >&2
    exit 2
fi
version=$1
output=$2
case "$output" in
    /*) ;;
    *) output="$PWD/$output" ;;
esac
repo=$(cd "$(dirname "$0")/.." && pwd)
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT

cd "$repo"
for platform in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64; do
    os=${platform%/*}
    arch=${platform#*/}
    archive_platform="$os-$arch"
    if [ "$platform" = windows/amd64 ]; then
        archive_platform=windows-x86_64
    fi
    name="rdt-$version-$archive_platform"
    mkdir "$scratch/$name"
    CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" "${GO:-go}" build -trimpath \
        -ldflags "-s -w -X rdt/internal/version.Value=$version" \
        -o "$scratch/$name/" ./cmd/rdt ./cmd/rdt-mcp ./cmd/rdt-grpc
    cp "docs/releases/$version.md" "$scratch/$name/RELEASE-NOTES.md"
    cp api/rdt/v1/rdt.proto "$scratch/$name/"
    if [ -f LICENSE ]; then
        cp LICENSE "$scratch/$name/"
    fi

    modules=$(CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" "${GO:-go}" list -deps \
        -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' \
        ./cmd/rdt ./cmd/rdt-mcp ./cmd/rdt-grpc)
    {
        printf 'Go standard library and runtime\n\n'
        cat "$("${GO:-go}" env GOROOT)/LICENSE"
        printf '%s\n' "$modules" | LC_ALL=C sort -u | while read -r module module_version dir; do
            [ -n "$module" ] || continue
            for notice in "$dir"/LICENSE* "$dir"/NOTICE* "$dir"/COPYING* "$dir"/PATENTS*; do
                [ -f "$notice" ] || continue
                printf '\n\n%s %s (%s)\n\n' "$module" "$module_version" "${notice##*/}"
                cat "$notice"
            done
        done
    } > "$scratch/$name/THIRD-PARTY-NOTICES.txt"

    if [ "$os" = windows ]; then
        (cd "$scratch" && zip -qr "$name.zip" "$name")
    else
        tar -czf "$scratch/$name.tar.gz" -C "$scratch" "$name"
    fi
done

(
    cd "$scratch"
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum ./*.tar.gz ./*.zip > SHA256SUMS
    else
        shasum -a 256 ./*.tar.gz ./*.zip > SHA256SUMS
    fi
)
mkdir -p "$(dirname "$output")"
mkdir "$output"
mv "$scratch"/*.tar.gz "$scratch"/*.zip "$scratch/SHA256SUMS" "$output/"
printf 'Release archives are in %s\n' "$output"
