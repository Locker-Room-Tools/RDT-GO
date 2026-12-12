#!/bin/sh
set -eu

fail() {
    printf 'rdt %s: %s\n' "$operation" "$*" >&2
    exit 1
}

ask() {
    while :; do
        printf 'Install %s? [y/N] ' "$1" >&3
        IFS= read -r answer <&3 || fail 'Installation cancelled.'
        case "$answer" in
            [Yy]|[Yy][Ee][Ss]) return 0 ;;
            ''|[Nn]|[Nn][Oo]) return 1 ;;
        esac
    done
}

cleanup() {
    status=$?
    if [ -n "$stage" ]; then
        if [ "$status" -ne 0 ]; then
            for name in $installed; do
                rm -f "$bin_dir/$name"
            done
        fi
        rm -rf "$stage"
    fi
    rm -rf "$scratch"
}

sha256() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$@"
    else
        shasum -a 256 "$@"
    fi
}

remove_portable_file() {
    target="$bin_dir/$1"
    if [ -L "$target" ] || { [ -e "$target" ] && [ ! -f "$target" ]; }; then
        printf 'Cannot remove %s: expected a regular file.\n' "$target" >&2
        return 1
    fi
    [ -e "$target" ] || return 0
    if [ "$1" = rdt.proto ]; then
        # Keep the hashes of shipped contracts so older installs can be removed.
        digest=$(sha256 < "$target") || digest=
        case "${digest%% *}" in
            53017171a8331a9d16883b5ca3e92d4e734d5efb1a62e8c21d919178b951b06f|\
            4be0116ad205078bd09d8ee8ddb3e20510ec813b1c09250af6ac13334897e940|\
            0f22c522716fb2768b05c1d329e1a36fc49a994d7a27f6997d537cf805c801f6) ;;
            *)
                printf 'Cannot remove %s: expected an unmodified RDT release contract.\n' "$target" >&2
                return 1
                ;;
        esac
    fi
    rm -f "$target"
}

uninstall() {
    case "$1" in
        all) set -- rdt rdt-mcp rdt-grpc ;;
        rdt|rdt-mcp|rdt-grpc) ;;
        *) fail 'Choose rdt, rdt-mcp, rdt-grpc, or all.' ;;
    esac

    if [ ! -e "$bin_dir" ] && [ ! -L "$bin_dir" ]; then
        printf 'No RDT installation found in %s.\n' "$bin_dir"
        return
    fi
    [ -d "$bin_dir" ] && [ -x "$bin_dir" ] || fail "Cannot access directory $bin_dir."
    lock="$bin_dir/.rdt-install"
    mkdir "$lock" || fail "Cannot acquire the installation directory $lock."
    trap 'rmdir "$lock"' EXIT
    trap 'exit 1' HUP INT TERM

    failed=false
    for component in "$@"; do
        if remove_portable_file "$component"; then
            if [ "$component" = rdt-grpc ] &&
                [ ! -e "$bin_dir/rdt-grpc.exe" ] && [ ! -L "$bin_dir/rdt-grpc.exe" ]; then
                remove_portable_file rdt.proto || failed=true
            fi
        else
            failed=true
        fi
    done
    remaining=false
    for name in rdt rdt-mcp rdt-grpc rdt.exe rdt-mcp.exe rdt-grpc.exe; do
        if [ -e "$bin_dir/$name" ] || [ -L "$bin_dir/$name" ]; then remaining=true; fi
    done
    if ! "$remaining"; then
        for name in rdt-LICENSE.txt rdt-THIRD-PARTY-NOTICES.txt; do
            remove_portable_file "$name" || failed=true
        done
    fi
    if "$failed"; then fail 'Some files remain. Resolve the errors above and retry.'; fi
    printf 'RDT uninstall complete in %s.\n' "$bin_dir"
}

main() {
    operation=install
    releases=https://github.com/Locker-Room-Tools/RDT-GO/releases
    version=
    bin_dir=
    uninstall_component=
    mcp=false
    grpc=false
    prompt=true
    while [ "$#" -gt 0 ]; do
        case "$1" in
            --mcp) mcp=true; prompt=false ;;
            --grpc) grpc=true; prompt=false ;;
            --non-interactive) prompt=false ;;
            --bin-dir|--version|--uninstall)
                [ "$#" -ge 2 ] && [ -n "$2" ] || fail "$1 requires a value."
                case "$1" in
                    --bin-dir) bin_dir=$2 ;;
                    --version) version=$2 ;;
                    --uninstall)
                        [ -z "$uninstall_component" ] || fail 'Choose a single --uninstall component.'
                        uninstall_component=$2
                        operation=uninstall
                        ;;
                esac
                shift
                ;;
            -h|--help)
                printf '%s\n' 'Usage: sh install.sh [--mcp] [--grpc] [--non-interactive] [--version vX.Y.Z] [--bin-dir DIR]' \
                    '       sh install.sh --uninstall {rdt|rdt-mcp|rdt-grpc|all} [--bin-dir DIR]'
                return
                ;;
            *) fail "Unknown option: $1" ;;
        esac
        shift
    done

    case "$(uname -s)" in
        Darwin) os=darwin ;;
        Linux) os=linux ;;
        *) fail 'This script supports Linux and macOS. On Windows, use install.ps1.' ;;
    esac

    if [ -z "$bin_dir" ]; then
        [ -n "${HOME:-}" ] || fail 'Set HOME or specify --bin-dir.'
        bin_dir="$HOME/.local/bin"
    fi
    case "$bin_dir" in
        /*) ;;
        *) bin_dir="$PWD/$bin_dir" ;;
    esac
    if [ -n "$uninstall_component" ]; then
        if "$mcp" || "$grpc" || ! "$prompt" || [ -n "$version" ]; then
            fail '--uninstall accepts only --bin-dir.'
        fi
        uninstall "$uninstall_component"
        return
    fi

    case "$(uname -m)" in
        x86_64|amd64) arch=amd64 ;;
        arm64|aarch64) arch=arm64 ;;
        *) fail 'RDT requires an amd64 or arm64 system.' ;;
    esac
    if "$prompt" && ( : </dev/tty ) 2>/dev/null; then
        exec 3<>/dev/tty
        printf 'RDT CLI will be installed. Choose optional components.\n' >&3
        if ask 'the MCP adapter (rdt-mcp)'; then mcp=true; fi
        if ask 'the local gRPC server (rdt-grpc)'; then grpc=true; fi
        exec 3>&-
    fi

    if [ -z "$version" ]; then
        url=$(curl -fsSIL --proto '=https' --proto-redir '=https' -o /dev/null -w '%{url_effective}' "$releases/latest")
        version=${url#"$releases/tag/"}
    fi
    printf '%s\n' "$version" | awk 'NR == 1 && /^v[0-9]+\.[0-9]+\.[0-9]+$/ { valid = 1 }
        END { exit !(NR == 1 && valid) }' || fail 'Expected a release version of the form vX.Y.Z.'

    base="rdt-$version-$os-$arch"
    archive="$base.tar.gz"
    scratch=$(mktemp -d)
    stage=
    installed=
    trap cleanup EXIT
    trap 'exit 1' HUP INT TERM

    printf 'Downloading RDT %s for %s/%s.\n' "$version" "$os" "$arch"
    url="$releases/download/$version"
    curl -fsSL --proto '=https' --proto-redir '=https' -o "$scratch/SHA256SUMS" "$url/SHA256SUMS"
    checksum=$(awk -v file="$archive" '
        $2 == "./" file || $2 == file {
            if (length($1) != 64 || $1 ~ /[^0-9a-fA-F]/) exit 1
            print $1
            matches++
        }
        END { if (matches != 1) exit 1 }
    ' "$scratch/SHA256SUMS") || fail "No unique checksum for $archive."
    curl -fsSL --proto '=https' --proto-redir '=https' -o "$scratch/$archive" "$url/$archive"
    (
        cd "$scratch"
        printf '%s  %s\n' "$checksum" "$archive" > checksum
        sha256 -c checksum
    ) || fail "Checksum verification failed for $archive."

    mkdir -p "$bin_dir"
    lock="$bin_dir/.rdt-install"
    mkdir "$lock" || fail "Cannot acquire the installation directory $lock."
    stage=$lock
    set -- rdt
    if "$mcp"; then set -- "$@" rdt-mcp; fi
    if "$grpc"; then set -- "$@" rdt-grpc rdt.proto; fi
    set -- "$@" rdt-LICENSE.txt rdt-THIRD-PARTY-NOTICES.txt
    for name in "$@"; do
        mode=644
        member=$name
        case "$name" in
            rdt|rdt-mcp|rdt-grpc) mode=755 ;;
            rdt-LICENSE.txt) member=LICENSE ;;
            rdt-THIRD-PARTY-NOTICES.txt) member=THIRD-PARTY-NOTICES.txt ;;
        esac
        tar -xOzf "$scratch/$archive" "$base/$member" > "$stage/$name"
        [ -s "$stage/$name" ] || fail "The archive contains an empty $member."
        chmod "$mode" "$stage/$name"
        target="$bin_dir/$name"
        if [ -L "$target" ] || { [ -e "$target" ] && ! { [ -f "$target" ] && cmp -s "$stage/$name" "$target"; }; }; then
            fail "$target already exists with different contents. Choose another --bin-dir."
        fi
    done

    for name in "$@"; do
        target="$bin_dir/$name"
        if [ ! -e "$target" ]; then
            installed="$installed $name"
            mv "$stage/$name" "$target"
        fi
    done
    printf 'RDT %s is ready in %s.\n' "$version" "$bin_dir"
    case ":${PATH:-}:" in
        *":$bin_dir:"*) ;;
        *) printf 'Add %s to PATH to run RDT by name.\n' "$bin_dir" ;;
    esac
}

main "$@"
