#!/bin/sh
# Builds ../build/toh-lora-<version>-<release>.aarch64.rpm (Go binary cross-compiled, app is pure QML).
# Needs go, python3 + Pillow (icon), rpmbuild (Arch: pacman -S rpm-tools).
# Sailfish has rpm 4.16, so the package is written in rpm v4 format with a gzip payload.
set -eu
cd "$(dirname "$0")"
VERSION=0.1.0

OUT=$(cd .. && pwd)/build
TOP=$OUT/rpm
rm -rf "$TOP" && mkdir -p "$TOP/SOURCES"
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o "$TOP/SOURCES/toh-lorad" ./cmd/toh-lorad
python3 app/make_icon.py "$TOP/SOURCES/icons" >/dev/null
cp toh-lora-cover.yaml app/toh-lora.qml app/toh-lora.desktop app/io.github.lorenz_graf.TohLora.service "$TOP/SOURCES/"

rpmbuild -bb --quiet --target aarch64-unknown-linux \
    --define "_topdir $TOP" \
    --define "tl_version $VERSION" \
    --define "_binary_payload w9.gzdio" \
    --define "_rpmformat 4" \
    rpm/toh-lora.spec
rm -f "$OUT"/toh-lora-*.rpm
mv "$TOP"/RPMS/aarch64/*.rpm "$OUT/"
rm -rf "$TOP"
echo "built: $(ls "$OUT"/toh-lora-*.rpm)"
