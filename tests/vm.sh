#!/bin/sh
# run from the repository root with absolute paths to the kernel and busybox
set -eu
: "${KERNEL:?set KERNEL to a Linux x86_64 bzImage}"
: "${BUSYBOX:?set BUSYBOX to a static busybox with cpio and sh}"
QEMU=${QEMU:-qemu-system-x86_64}
make all
d=$(mktemp -d)
trap 'rm -rf "$d"' EXIT
root=$d/root
mkdir -p "$root"/bin "$root"/proc "$root"/dev "$root"/tmp
cp "$BUSYBOX" "$root/bin/busybox"
ln -s busybox "$root/bin/sh"
cp bin/csm bin/sequence-v? "$root/bin/"
CGO_ENABLED=0 go test -c -o "$root/check" ./tests
cat > "$root/init" <<'INIT'
#!/bin/busybox sh
export PATH=/bin
busybox mount -t devtmpfs devtmpfs /dev
busybox mount -t proc proc /proc
busybox uname -a
export CSM_BIN=/bin
if /check -test.v -test.timeout=120s; then
 echo csm-guest-pass
else
 echo csm-guest-fail
fi
busybox poweroff -f
INIT
chmod +x "$root/init"
(cd "$root" && find . -print | "$BUSYBOX" cpio -o -H newc) > "$d/initramfs"
for cores in 1 4; do
 echo "guest vcpus=$cores"
 timeout 180 "$QEMU" -accel tcg -cpu max -smp "$cores" -m 384M -nodefaults \
  -display none -serial stdio -nic none -no-reboot -kernel "$KERNEL" \
  -initrd "$d/initramfs" -append 'console=ttyS0 quiet panic=-1 random.trust_cpu=on' >"$d/log" 2>&1 || { cat "$d/log";exit 1; }
 cat "$d/log"
 grep -q '^csm-guest-pass' "$d/log"
done
