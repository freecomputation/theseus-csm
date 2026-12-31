#!/bin/sh
# run from the repository root with absolute paths to the kernel and busybox
set -eu
: "${KERNEL:?set KERNEL to a Linux x86_64 bzImage}"
: "${BUSYBOX:?set BUSYBOX to a static busybox with cpio and sh}"
QEMU=${QEMU:-qemu-system-x86_64}
make all
: "${NBD_MODULE:?set NBD_MODULE to matching nbd.ko or nbd.ko.xz}"
d=$(mktemp -d)
trap 'rm -rf "$d"' EXIT
root=$d/root
mkdir -p "$root"/bin "$root"/proc "$root"/dev "$root"/tmp
cp "$BUSYBOX" "$root/bin/busybox"
ln -s busybox "$root/bin/sh"
case "$NBD_MODULE" in
 *.xz) xz -dc "$NBD_MODULE" >"$root/nbd.ko" ;;
 *) cp "$NBD_MODULE" "$root/nbd.ko" ;;
esac
mkdir "$root/sys"
cp bin/driver-v? bin/csm bin/sequence-v? "$root/bin/"
CGO_ENABLED=0 go test -c -o "$root/check" ./tests
cat > "$root/init" <<'INIT'
#!/bin/busybox sh
export PATH=/bin
busybox mount -t devtmpfs devtmpfs /dev
busybox mount -t proc proc /proc
busybox mount -t sysfs sysfs /sys
busybox uname -a
busybox insmod /nbd.ko nbds_max=1 || busybox poweroff -f
export CSM_TEST_DISK=/dev/nvme0n1 CSM_TEST_INIT=isolated
export CSM_BIN=/bin
if /check -test.v -test.timeout=240s; then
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
 printf 'theseus-csm disposable m2\n' >"$d/disk"
 truncate -s 8M "$d/disk"
 timeout 300 "$QEMU" -accel tcg -cpu max -smp "$cores" -m 384M -nodefaults \
  -drive file="$d/disk",format=raw,if=none,id=data -device nvme,drive=data,serial=csmtest \
  -display none -serial stdio -nic none -no-reboot -kernel "$KERNEL" \
  -initrd "$d/initramfs" -append 'console=ttyS0 quiet panic=-1 random.trust_cpu=on' >"$d/log" 2>&1 || { cat "$d/log";exit 1; }
 cat "$d/log"
 grep -q '^csm-guest-pass' "$d/log"
 python3 tests/check_disk.py "$d/disk" linux
done
