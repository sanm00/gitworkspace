#!/bin/sh
# Install the native gws binary from a GitHub release without requiring Go.
set -eu

fail() {
    printf 'gws install: %s\n' "$*" >&2
    exit 1
}

download() {
    curl -q -fsSL --proto '=https' --proto-redir '=https' --retry 2 -o "$2" "$1"
}

install_gws() {
    case "$(uname -s)" in
        Darwin) os=darwin ;;
        Linux) os=linux ;;
        *) fail "only macOS and Linux are supported" ;;
    esac
    case "$(uname -m)" in
        arm64|aarch64) arch=arm64 ;;
        x86_64|amd64) arch=amd64 ;;
        *) fail "only arm64 and amd64 are supported" ;;
    esac

    releases=https://github.com/sanm00/gitworkspace/releases
    version=${GWS_VERSION:-latest}
    if [ "$version" = latest ]; then
        manifest=$releases/latest/download/SHA256SUMS
    else
        case "$version" in
            *[!a-zA-Z0-9.-]*|[!v]*) fail "expected a release tag such as v1.2.3" ;;
        esac
        manifest=$releases/download/$version/SHA256SUMS
    fi

    dest=${GWS_INSTALL_DIR:-"$HOME/.local/bin"}
    case "$dest" in
        /*) ;;
        *) dest=$PWD/$dest ;;
    esac
    mkdir -p "$dest"
    if [ -L "$dest/gws" ] || { [ -e "$dest/gws" ] && [ ! -f "$dest/gws" ]; }; then
        fail "refusing to replace a symlink or non-file at $dest/gws"
    fi
    tmp=$(mktemp -d "$dest/.gws-install.XXXXXXXX")
    trap 'rm -rf "$tmp"' EXIT
    trap 'exit 1' HUP INT TERM

    download "$manifest" "$tmp/SHA256SUMS"
    # Pin the archive URL to the tag in the manifest even if latest changes.
    suffix=${os}_${arch}.tar.gz
    archive=$(awk -v platform="${os}_${arch}" '
        NF == 2 && length($1) == 64 && $1 ~ /^[0-9a-f]+$/ &&
        $2 ~ ("^gws_v[0-9]+[.][0-9]+[.][0-9]+(-(alpha|beta|rc)[.][0-9]+)?_" platform "[.]tar[.]gz$") {
            name = $2
            matches++
        }
        END { if (matches != 1) exit 1; print name }
    ' "$tmp/SHA256SUMS") || fail "missing or ambiguous checksum for $suffix"
    tag=${archive#gws_}
    tag=${tag%%_*}
    [ "$version" = latest ] || [ "$tag" = "$version" ] || fail "unexpected release tag $tag"
    expected=$(awk -v name="$archive" '$2 == name {print $1}' "$tmp/SHA256SUMS")
    download "$releases/download/$tag/$archive" "$tmp/package"
    if command -v sha256sum >/dev/null 2>&1; then
        digest=$(sha256sum < "$tmp/package")
    else
        digest=$(shasum -a 256 < "$tmp/package")
    fi
    [ "${digest%% *}" = "$expected" ] || fail "SHA-256 mismatch for $archive"

    tar -xOzf "$tmp/package" gws > "$tmp/gws"
    chmod 755 "$tmp/gws"
    [ "$("$tmp/gws" --version)" = "gws $tag" ] || fail "unexpected binary version"
    mv -f "$tmp/gws" "$dest/gws"
    printf 'Installed gws %s at %s/gws\n' "$tag" "$dest"
    if "$dest/gws" help skill >/dev/null 2>&1; then
        printf 'Next: "%s/gws" skill install "$HOME/.agents/skills"\n' "$dest"
    else
        printf 'This release does not include skill installation.\n' >&2
    fi
}

install_gws
