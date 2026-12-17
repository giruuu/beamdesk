#!/usr/bin/env bash
set -euo pipefail
unset CDPATH
cd "$(dirname "$0")/.."

# Example on macOS with Xcode Command Line Tools:
# PACKAGE_TARGETS=macos-arm64,macos-x64 make package
# Both architectures need Apple's SDK for the agent's CoreGraphics bindings.
targets=${PACKAGE_TARGETS:-windows-x64,relay-linux-x64}
if [[ $(uname -s) == Darwin && -z ${PACKAGE_TARGETS:-} ]]; then
    targets="macos-native,$targets"
fi

if [[ ${SKIP_WEB_BUILD:-0} != 1 ]]; then
    make build-web
fi

out="$PWD/dist"
mkdir -p "$out"
stage=$(mktemp -d "$out/.package.XXXXXX")
trap 'rm -rf "$stage"' EXIT

package_mac() {
    local arch=$1 goarch clangarch
    if [[ $(uname -s) != Darwin ]]; then
        echo "macOS packages require a Mac with Xcode Command Line Tools." >&2
        exit 1
    fi
    if [[ $arch == native ]]; then
        arch=$(uname -m)
    fi
    case $arch in
        arm64) goarch=arm64; clangarch=arm64 ;;
        x64|x86_64) arch=x64; goarch=amd64; clangarch=x86_64 ;;
        *) echo "Unsupported Mac architecture: $arch" >&2; exit 1 ;;
    esac

    local name="BeamDesk-macOS-$arch"
    local dir="$stage/$name"
    local contents="$dir/BeamDesk.app/Contents"
    mkdir -p "$contents/MacOS"
    # Match clang's compile and link architecture to Go, including on Intel <-> ARM builds.
    (cd agent && GOOS=darwin GOARCH="$goarch" CGO_ENABLED=1 \
        CGO_CFLAGS="-arch $clangarch" CGO_LDFLAGS="-arch $clangarch" \
        go build -trimpath -ldflags "-s -w" -o "$contents/MacOS/beamdesk-bin" ./cmd/beamdesk)
    cp packaging/macos/Info.plist "$contents/"
    install -m 755 packaging/macos/beamdesk "$contents/MacOS/beamdesk"
    install -m 755 packaging/macos/beamdesk "$contents/MacOS/beamdesk.command"
    install -m 755 "packaging/macos/Start BeamDesk.command" "$dir/"
    cp packaging/macos/FIRST-TIME-MAC.txt "$dir/"
    if command -v ditto >/dev/null; then
        # Release files need executable modes, without build-machine metadata.
        ditto -c -k --norsrc --noextattr --noacl --keepParent "$dir" "$stage/$name.zip"
    else
        (cd "$stage" && zip -qry "$name.zip" "$name")
    fi
}

package_windows() {
    local dir="$stage/windows"
    mkdir -p "$dir"
    (cd agent && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
        go build -trimpath -ldflags "-s -w" -o "$dir/beamdesk.exe" ./cmd/beamdesk)
    # Ship CRLF batch files even from Unix checkouts.
    for file in packaging/windows/*.bat packaging/windows/*.txt; do
        awk '{ sub(/\r$/, ""); printf "%s\r\n", $0 }' "$file" > "$dir/${file##*/}"
    done
    (cd "$dir" && zip -q "$stage/BeamDesk-Windows-x64.zip" beamdesk.exe *.bat *.txt)
}

package_relay() {
    local arch=$1 goarch=$1 dir="$stage/relay-$1"
    if [[ $arch == x64 ]]; then
        goarch=amd64
    fi
    mkdir -p "$dir"
    (cd relay && GOOS=linux GOARCH="$goarch" CGO_ENABLED=0 \
        go build -trimpath -ldflags "-s -w" -o "$dir/beamdesk-relay" .)
    cp -R agent/cmd/beamdesk/webdist "$dir/web"
    cat > "$dir/README-RELAY.txt" <<'README'
BeamDesk signaling relay for Linux

Run ./beamdesk-relay --web-dir ./web to serve the pairing web app and listen on
port 8080 (or set WEB_DIR=./web and PORT=8080). Set RELAY_SECRET to restrict
room creation and enter the same value in BeamDesk's Relay Shared Secret field
(or --relay-secret). For public HTTPS/WSS access, place beamdesk-relay behind a
TLS reverse proxy with WebSocket support. Check /health for status.
README
    COPYFILE_DISABLE=1 tar -czf "$stage/BeamDesk-Relay-Linux-$arch.tar.gz" \
        -C "$dir" beamdesk-relay README-RELAY.txt web
}

IFS=, read -r -a selected <<< "$targets"
for target in "${selected[@]}"; do
    echo "Packaging $target"
    case $target in
        macos-native|macos-arm64|macos-x64) package_mac "${target#macos-}" ;;
        windows-x64) package_windows ;;
        relay-linux-x64|relay-linux-arm64) package_relay "${target#relay-linux-}" ;;
        *) echo "Unknown PACKAGE_TARGETS entry: $target" >&2; exit 1 ;;
    esac
done

shopt -s nullglob
archives=("$stage"/*.zip "$stage"/*.tar.gz)
mv "${archives[@]}" "$out/"
(
    cd "$out"
    if command -v sha256sum >/dev/null; then
        sha256sum BeamDesk-*.zip BeamDesk-*.tar.gz
    else
        shasum -a 256 BeamDesk-*.zip BeamDesk-*.tar.gz
    fi
) > "$stage/SHA256SUMS.txt"
mv "$stage/SHA256SUMS.txt" "$out/"
cat "$out/SHA256SUMS.txt"
