#!/bin/sh
# Build a one-way guest transition. Keep the target initrd non-recursive.
set -eu
out=${1:?private build directory}
root=$out/root
cp "${KERNEL_NEXT:?set KERNEL_NEXT to the target bzImage}" "$root/next.kernel"
cp "$out/initrd" "$root/next.initrd"
(cd "$root" && find . -print | "$BUSYBOX" cpio -o -H newc) >"$out/transition"
