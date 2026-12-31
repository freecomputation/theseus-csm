#!/bin/sh
# Called from integration/ in a private temporary build directory.
set -eu
out=$1
root=$out/root
criu=${CRIU:-$(command -v criu)}
cp "$criu" "$root/criu"
cp "$BUSYBOX" "$root/busybox"
cp "$out/input" "$root/input"
mkdir -p "$root/tmp" "$root/work" "$root/images" "$root/lib" "$root/lib64"
gcc -static -O0 -Wall -Wextra -Werror -o "$root/probe" native/probe.c
LD_LIBRARY_PATH=${CRIU_LIB:-} ldd "$criu" >"$out/ldd"
if grep -q 'not found' "$out/ldd"; then cat "$out/ldd"; exit 1; fi
awk '$2=="=>" && $3 ~ /^\// {print $3}' "$out/ldd" | while read -r lib; do
 cp -L "$lib" "$root/lib/"
done
cp -L /lib64/ld-linux-x86-64.so.2 "$root/lib64/"
(cd "$root" && find . -print | "$BUSYBOX" cpio -o -H newc) >"$out/initrd"
