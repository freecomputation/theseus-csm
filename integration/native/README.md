# theseus-csm · milestone 5

preserve a native linux process tree across a guest kernel version change.
the test uses criu for process checkpoint and restore and the milestone 4
kexec path for the kernel change. the parent and child do not serialize
their own execution state.

## acceptance criteria

- checkpoint a running c program and its unmodified busybox cat child.
  carry private heap and stack data, process identities, open regular
  file positions and a live pipe across kexec.
- require post-switch work that depends on pre-switch memory and a fresh
  challenge. compare the byte stream and file positions independently.
- reject damaged images and stale or duplicate restore attempts. link
  the native checkpoint to the matching theseus-ccm generation and test
  the final ccm snapshot against a separate continuous calculation.
- run both directions between two linux releases in disposable guests.
  distinguish checkpoint and reconstruction from uninterrupted execution.

## reproduce

start with the [ccm checkout and vm tools](../README.md#run) and
[kernel setup](../kernel.md#run-the-trials). both kernels must support
kexec, checkpoint/restore and cgroup v2. use matching module directories
whose basenames are the full kernel release strings. the
[build script](build.sh) expects the listed modules as individual
`.ko.xz` files, as packaged in the tested debian cloud kernels.

the linux amd64 build host also needs gcc with static libc, xz, ldd,
a trusted dynamically linked criu binary and its shared libraries.
busybox needs cpio, insmod, ip and cat. set CRIU_LIB if criu's libraries
are outside the host loader's search path. only use trusted inputs since
the build runs ldd. from the repository root run

```sh
export KERNEL=/path/to/vmlinuz-6.12.107+deb13-cloud-amd64
export KERNEL_NEXT=/path/to/vmlinuz-6.12.117+deb13-cloud-amd64
export MODULES=/path/to/lib/modules/6.12.107+deb13-cloud-amd64
export MODULES_NEXT=/path/to/lib/modules/6.12.117+deb13-cloud-amd64
export BUSYBOX=/path/to/busybox
export CRIU=/path/to/criu
make native-switch
```

this starts a fresh vm per direction. no host module loading or host
process checkpointing is involved. the guests have loopback only.

## how the test works

1. the controller checks ccm generation 1 after 777 instructions. the
   guest starts the [parent](probe.c) and its cat child. the parent
   sends 1,234 bytes of random input through a pipe and waits until
   they reach the output file. an exclusive start marker prevents
   simply launching the program again.
2. the guest checks the controller's next epoch and the active ccm
   generation and parent digest before dumping the tree. criu stops
   the tasks. the guest writes the images and work files to a bounded
   6 mib record at offset 1 mib on the disposable nvme device. the
   controller independently reads the disk and checks the sha256 receipt.
3. kexec starts the other kernel. the guest verifies the previous boot
   id, receipt and ccm binding before unpacking. it allows one restore
   attempt per successor boot after validation. the controller supplies
   the next epoch because the new guest's local counter starts over.
4. before releasing the parent, the guest reads both file offsets from
   procfs. the controller sends a new 32-byte challenge. the parent
   fingerprints its private buffers again with that challenge, forwards
   the remaining input and challenge through the pipe, and waits for
   cat to exit successfully. the controller checks the fingerprints,
   final input position and sha256 of the entire output. ccm resumes
   and its full snapshot is compared with a separate continuous run.

## limits

the process tree pauses at a controlled point with the pipe drained
and open. file contents are copied separately and the immutable input
and executables are present in both boot images. this covers one local
tree without external sockets, pending pipe bytes or arbitrary devices.
the original tasks exit and criu reconstructs them with the same pids.
the guest init restarts and the host kernel stays up.

use disposable data only. the image contains plaintext process memory.
the controller and guests are trusted. the receipt detects mismatches,
and does not authenticate a malicious guest. a failed dump or restore
can lose the workload. there is no crash rollback or durable replay
protection across repeated boots. native mode requires the same ccm
parent on both sides, so it cannot be combined with rolling mode.
