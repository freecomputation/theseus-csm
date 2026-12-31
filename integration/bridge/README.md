# theseus-csm · milestone 6

move a computation with operating-system resources between running
linux and netbsd guests on amd64. use a shared disposable raw nvme
namespace and one trusted controller. each guest runs a native build
of the same cooperative worker.

## acceptance criteria

- start on each operating system and alternate through both directions.
- preserve a regular file's bytes and permissions, a shared cursor on
  duplicated descriptors, and the unread contents of a pipe.
- bind each resource image to the current theseus-ccm snapshot and
  previous record. independently verify every generation, the final
  byte stream and the continuous reference computation.
- reject damaged state, wrong grants and replay. swap user-space
  block drivers during publication on both systems.

this tests reconstruction of selected kernel resources at a cooperative
boundary. neither kernel interprets the other's process image. native
registers, pids, arbitrary syscalls and the host kernel are outside scope.

## run

use the [sibling ccm checkout and host tools](../README.md#run) and
[netbsd boot configuration](../../README.md#netbsd-amd64). the linux
kernel needs built-in nvme and a serial console. the static busybox
must include sh, mount, uname and cpio. qemu must support the nvme
share-rw option. run from the repository root with absolute paths.

```sh
export KERNEL=/path/to/linux-amd64-bzImage
export BUSYBOX=/path/to/static-busybox
export BASE=/path/to/extracted-netbsd-amd64-base
export BOOT_ISO=/path/to/netbsd-serial-sd0a.iso
export MAKEFS=/path/to/nbmakefs
make cross-kernel
```

the [controller](../cross.py) starts three pairs of isolated guests.
each pair gets two 512 mib guests and one fresh 8 mib raw data disk.
the netbsd ffs root uses a separate temporary usb device. the linux
root is an initramfs. the serial ports carry grants and receipts.
neither guest has a network interface configured by qemu. never run
the guest worker against a host disk or mount a shared filesystem here.

## ownership and records

the controller sends a generation and expected page digest to one worker
at a time. the starting system is encoded at byte 224 of the checkpoint
page. generation parity selects the next writer. each new generation
uses an empty slot at (generation + 1) mib. even a partially occupied
successor stops the attempt. linux invalidates its raw block cache
before reading and netbsd uses the raw character device.

each slot holds three consecutive 4 kib pages. the first two contain
identical [ccm records](../record.go) with a parent digest, epoch,
generation, resource digest and 136-byte snapshot. the third contains
the eight-byte CSMFILE1 marker, big-endian 32-bit cursor and mode,
256 file bytes and 32 bytes of pipe data. generation six has an empty
pipe, represented by zero padding. the initial file and queue are random.

## what crosses the boundary

the [worker](resources.go) reconstructs a regular file with mode 0640,
seeks to the saved cursor, duplicates the descriptor and fills a pipe.
it copies the queued bytes through the duplicate and checks the new
position through the original. it captures the actual file contents,
permissions and cursor. except on the final turn, it writes the sha256
of the new ccm snapshot to the pipe, closes the writer and drains the
unread bytes for transfer. both descriptors and pipe ends are local
to that turn. the first cursor is 13 and the last is 205.

the guest swaps the milestone 2 driver during the journal write and
flushes before acknowledging. the controller derives the expected file
and pipe state separately, checks both copies and the resource page,
rejects replay, and checks the complete history at the end. the paced
and continuous references use the same ccm implementation in separate
host sessions. the controller never rewrites guest commits.

## limits

this is a cooperative handoff between two kernels that stay running.
the workers pause at known boundaries. duplicate descriptor relationships
are fixed by the workload. the test does not preserve inode numbers,
process memory, task identity, locks, arbitrary pipes or external sockets.
both guests can physically write the shared namespace. one trusted
controller serializes operations. checks detect inconsistent records
but do not fence a hostile guest or recover a torn write automatically.
