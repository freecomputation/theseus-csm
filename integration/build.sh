#!/bin/sh
# Run from integration/ with an empty private output directory.
set -eu
: "${BUSYBOX:?set BUSYBOX to a static busybox with cpio}"
out=${1:?output directory}
root=$out/root
mkdir -p "$root/dev" "$root/proc" "$root/sys"
cp "$out/program" "$root/program"
export CGO_ENABLED=0 GOOS=linux GOARCH=amd64
go build -o "$root/init" ./guest
for v in v1 v2; do
 go build -ldflags "-X main.version=$v" -o "$root/driver-$v" github.com/freecomputation/theseus-csm/cmd/block-driver
done
go build -o "$out/ccm" github.com/freecomputation/theseus-ccm/cmd/theseus-ccm
(cd "$root" && find . -print | "$BUSYBOX" cpio -o -H newc) > "$out/initrd"
