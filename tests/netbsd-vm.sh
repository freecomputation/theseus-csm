#!/bin/sh
# Build a private ffs root from extracted NetBSD/amd64 base files.
set -eu
: "${BASE:?path to extracted netbsd base set}"
: "${BOOT_ISO:?netbsd kernel boot iso configured for serial and sd0a}"
: "${MAKEFS:?path to netbsd makefs or nbmakefs}"
QEMU=${QEMU:-qemu-system-x86_64}
d=$(mktemp -d)
trap 'rm -rf "$d"' EXIT
root=$d/root
mkdir -p "$root/bin" "$root/sbin" "$root/dev" "$root/tmp" "$root/etc" "$root/var/run"
cp -a "$BASE/lib" "$BASE/libexec" "$root/"
cp "$BASE/bin/sh" "$root/bin/"
for file in init mount mount_tmpfs halt; do cp "$BASE/sbin/$file" "$root/sbin/"; done
export GOOS=netbsd GOARCH=amd64 CGO_ENABLED=0
go test -c -o "$root/check" ./tests
go build -o "$root/bin/csm" ./cmd/csm
for v in v1 v2; do
 go build -ldflags "-X main.version=$v" -o "$root/bin/driver-$v" ./cmd/block-driver
 go build -ldflags "-X main.version=$v" -o "$root/bin/sequence-$v" ./cmd/sequence
done
cat >"$root/etc/rc" <<'RC'
#!/bin/sh
export CSM_TEST_DISK=/dev/rld0d PATH=/bin:/sbin CSM_BIN=/bin
exec </dev/console >/dev/console 2>&1
mount -t tmpfs tmpfs /tmp
/check -test.timeout=240s -test.v
echo test-exit=$?
halt -p -n
RC
chmod +x "$root/etc/rc"
cat >"$d/spec" <<'SPEC'
. type=dir uid=0 gid=0 mode=0755
./dev type=dir uid=0 gid=0 mode=0755
./dev/console type=char device=netbsd,0,0 mode=600 gid=0 uid=0
./dev/null type=char device=netbsd,2,2 mode=666 gid=0 uid=0
./dev/zero type=char device=netbsd,2,12 mode=666 gid=0 uid=0
./dev/random type=char device=netbsd,46,0 mode=444 gid=0 uid=0
./dev/urandom type=char device=netbsd,46,1 mode=644 gid=0 uid=0
./dev/tty type=char device=netbsd,1,0 mode=666 gid=0 uid=0
./dev/rld0d type=char device=netbsd,69,3 mode=640 gid=5 uid=0
SPEC
"$MAKEFS" -t ffs -B little -F "$d/spec" -o version=1 -s 64m "$d/root.img" "$root"
printf 'theseus-csm disposable m2\n' >"$d/disk"
truncate -s 8M "$d/disk"
timeout 360 "$QEMU" -accel tcg -cdrom "$BOOT_ISO" -boot d -cpu max -m 512 \
 -nic none -display none -serial stdio -monitor none -no-reboot \
 -drive file="$d/disk",if=none,id=data,format=raw -device nvme,drive=data,serial=csmtest \
 -device usb-ehci,id=ehci -drive file="$d/root.img",if=none,id=stick,format=raw,snapshot=on \
 -device usb-storage,bus=ehci.0,drive=stick >"$d/log" 2>&1 || { cat "$d/log";exit 1; }
cat "$d/log"
grep -q '^test-exit=0' "$d/log"
python3 tests/check_disk.py "$d/disk" netbsd
