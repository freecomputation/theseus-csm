#!/bin/sh
set -eu
d=$1
: "${BASE:?netbsd base set}" "${MAKEFS:?nbmakefs}" "${BUSYBOX:?static busybox}"
export GOARCH=amd64 CGO_ENABLED=0
go build -o "$d/ccm" github.com/freecomputation/theseus-ccm/cmd/theseus-ccm
flags=
if [ "${2:-}" = native ]; then
 sh continuation/elf/build.sh "$d"
 flags="-X main.task=/task"
fi
for GOOS in linux netbsd; do
 export GOOS
 root=$d/$GOOS
 mkdir -p "$root/bin" "$root/sbin" "$root/dev" "$root/tmp" "$root/etc" "$root/var/run" "$root/proc" "$root/sys"
 cp "$d/program" "$root/program"
 if [ -n "$flags" ]; then cp "$d/task-$GOOS" "$root/task"; fi
 go build -ldflags "$flags" -o "$root/bridge" ./bridge
 for v in v1 v2; do
  go build -ldflags "-X main.version=$v" -o "$root/bin/driver-$v" github.com/freecomputation/theseus-csm/cmd/block-driver
 done
done
cp "$BUSYBOX" "$d/linux/bin/busybox"
cat >"$d/linux/init" <<'INIT'
#!/bin/busybox sh
export PATH=/bin CSM_BRIDGE=isolated
busybox mount -t devtmpfs devtmpfs /dev
busybox mount -t proc proc /proc
busybox mount -t sysfs sysfs /sys
busybox uname -sr
exec /bridge </dev/console >/dev/console 2>&1
INIT
chmod +x "$d/linux/init"
(cd "$d/linux" && find . -print | "$BUSYBOX" cpio -o -H newc) >"$d/initrd"
cp -a "$BASE/lib" "$BASE/libexec" "$root/"
cp "$BASE/bin/sh" "$root/bin/"
for file in init mount mount_tmpfs halt; do cp "$BASE/sbin/$file" "$root/sbin/"; done
cat >"$root/etc/rc" <<'RC'
#!/bin/sh
export PATH=/bin:/sbin CSM_BRIDGE=isolated
mount -t tmpfs tmpfs /tmp
exec /bridge </dev/console >/dev/console 2>&1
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
