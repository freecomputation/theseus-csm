# theseus-csm · milestone 3

transfer a shared memory region and a virtual disk between two separately
booted kernels. use theseus-ccm as the workload, preserving its native
checkpoint format. both kernels must remain up during a planned handoff.

## acceptance criteria

- move one file-backed pci shared memory allocation and one nvme namespace
  between guests. remove both from the source before enabling the target.
- require a fresh ownership epoch, exact parent checkpoint and consistent
  memory and disk records. reject stale grants and mismatched data.
- run the actual ccm evaluator inside both guests and use the milestone 2
  block driver for disk i/o. match the final 136 bytes against an independent
  uninterrupted run. test interruption between the disk and memory writes.
- keep the transfer boundary explicit. this is a single-host experiment
  with trusted guests. it does not migrate arbitrary process memory or
  replace a host kernel. the ccm replicated coordinator is a separate mode
  and must never advance the same computation in parallel.

## run

place theseus-ccm next to theseus-csm. the nested go module keeps the
original service and driver builds independent. the tested ccm revision
is [2dc33dc](https://github.com/freecomputation/theseus-ccm/commit/2dc33dcafc5490cfc5d97103c14cbfd59b27dddc).
the experiment builds both the guest library and reference executable
from that checkout. it does not need a second implementation of ccm.

use a linux amd64 host, go 1.23 or later, python 3.10+, a static busybox
with cpio and qemu-system-x86_64 with tcg, ivshmem-plain, nvme and acpi pci
hotplug. set KERNEL to an amd64 bzimage with built-in nvme, acpi pci
hotplug, virtio pci and console, sysfs pci resource mapping, procfs,
devtmpfs and serial console support. set BUSYBOX to the absolute path of
the static busybox executable. QEMU can override the emulator path.

from the parent of the two repositories:

```sh
cd theseus-csm/integration
go test ./...
go vet ./...
python3 handoff.py
python3 handoff.py --yield-first
```

each invocation uses a new private temporary directory. qmp runs over
stdio and each agent has a private virtio serial pipe. both vms have
networking disabled. no guest login, host device, host root privileges
or preexisting ccm namespace is required. the guest init is only for
these disposable images. it refuses to run outside pid 1.

## resource ownership

the single host controller serializes changes to a pair of qemu processes.
it reserves the target before hotplug. a loss of control, ambiguous
device transition or unexpected message aborts the trial. normal transfer
follows this order:

1. require both virtual pci buses clear of the managed devices. attach a
   2 mib shared file mapping and an 8 mib virtual nvme namespace to one
   guest only. the guest maps the first three pages via the pci bar.
2. grant one bounded ccm slice against an exact checkpoint digest, epoch,
   generation and instruction budget. verify the disk mirror, memory-only
   payload and ccm program binding before execution.
3. write the successor to the inactive disk slot. switch the user-space
   driver from v1 to v2 after the first sector and flush. then publish the
   same record to the inactive shared page. close guest descriptors and
   unmap the bar before responding.
4. unbind the guest nvme driver and wait for its namespace to disappear.
   remove the two devices sequentially. require qmp deletion events, a cleared pci
   inventory, release of the backing objects and failed guest opens of
   both former paths. reject a replay of the old step.
5. compare both new records with a separately paced ccm reference before
   changing the controller's accepted generation. the next guest must
   restore that exact record. a second continuous ccm run supplies the
   final byte comparison. no reference result is copied into a successor.

## checkpoint layout

two 4096-byte records alternate by generation parity at memory offsets
0 and 4096 and disk offsets 65536 and 69632. memory offset 8192 contains
an independent 4096-byte random application page. only its digest goes
to the disk. each record uses big-endian fields.

| offset | bytes | contents |
| ---: | ---: | --- |
| 0 | 8 | TCSM0001 |
| 8 | 8 | generation |
| 16 | 8 | ownership epoch |
| 24 | 32 | sha256 of parent record, zero for seed |
| 56 | 32 | sha256 of application page |
| 88 | 136 | unchanged ccm snapshot |
| 224 | 3872 | reserved, zero in these trials |

## integration boundary

ccm supplies program validation, deterministic execution, yield handling
and checkpoint restore. csm supplies device lifecycle, a local grant and
the commit decision. the host's accepted generation is volatile. the pair
of writes is not atomic. retained parent slots allow the live controller
to reject an incomplete update. restarting that controller or surviving
loss of the physical host is outside this test.

the ccm etcd mode is deliberately not run as a second writer. a future
replicated controller would need one transaction for the ccm successor,
parent revision and csm resource manifest, plus independent confirmation
that the source cannot still write the resources. lease expiry alone
cannot remove a pci device. the current code trusts both guests and the
single controller. it makes no claim of hostile guest containment.
