#!/bin/sh
set -eu
out=$1
for system in linux netbsd; do
 gcc -D"$(echo "$system" | tr 'a-z' 'A-Z')" -nostdlib -static -no-pie \
  -Wl,--build-id=none,-Ttext=0x401000,-Tbss=0x404000 \
  -o "$out/task-$system" continuation/elf/task.S
 objcopy -j .text -O binary "$out/task-$system" "$out/$system.text"
done
# Check the complete resume sequence, yield sites and tick instructions.
cmp -n 2144 "$out/linux.text" "$out/netbsd.text"
