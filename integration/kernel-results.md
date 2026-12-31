# milestone 4 · guest kernel replacement results

tested [theseus-csm 312e269](https://github.com/freecomputation/theseus-csm/commit/312e2692385c26948cac6f4195df282c8bdd247b)
with [theseus-ccm 2dc33dc](https://github.com/freecomputation/theseus-ccm/commit/2dc33dcafc5490cfc5d97103c14cbfd59b27dddc),
go 1.24.4 and qemu 10.0.13 under software emulation.
the source and target were debian linux amd64 cloud builds. each row
below is a separate disposable primary vm.

| trial | kernel change | primary vcpus | switch to ready | final ccm steps | byte match |
| --- | --- | ---: | ---: | ---: | ---: |
| [direct](kernel-direct.log) | 6.12.107 → 6.12.117 | 1 | 21.311 s | 4003 | 136/136 |
| [reverse](kernel-reverse.log) | 6.12.117 → 6.12.107 | 2 | 24.943 s | 4003 | 136/136 |
| [rolling](kernel-rolling.log) | 6.12.107 → 6.12.117 | 2 | 21.376 s | 4004 | 136/136 |

the controller clock measures from the switch request to a readable
successor notification. the times exclude staging and final workload
restoration. other emulated workloads could run concurrently. these
are trial observations, not performance estimates for hardware.

## direct and reverse

under each source kernel the guest committed 777 instructions. the same
qemu process retained the shared-memory device and virtual nvme disk.
the new kernel booted, validated the two checkpoint copies and the
memory-only payload, and completed the calculation. each log includes
the two kernel serial banners, kexec transition marker, boot ids and
reset count. the reverse test is an independent planned switch. it
does not demonstrate automatic recovery after a failed boot.

## rolling

the primary yielded after three instructions. the peer acquired both
devices and began executing after the controller observed the kernel
transition marker. 33 commits of 32 instructions each finished before
the successor notification, from +1.524 s to +20.941 s. a 34th slice
finished during handback. the peer stopped at step 1091. the primary
reacquired both devices and finished at step 4004. all 36 accepted
generations matched a separately paced reference. the final snapshot
also matched a continuous run.

## faults and limits

a preliminary direct run exposed a stale-grant bug. after a new boot the
in-memory epoch counter started over and the prior slot could still match
an older parent. the test detected acceptance before executing that stale
grant. the revised guest checks both slots and binds commands to the
current boot. the regression tests cover both slot parities. each final
vm trial rejected an invalid image, an unstaged switch, a duplicate load,
a switch while a grant was active and a prior-boot command.

a separate milestone 3 fault-injection regression timed out during
rapid reattachment for a corrupt-page check. a retry passed. the exact
cause was not isolated. the controller now explicitly unbinds nvme in
the guest and waits for its namespace and each pci device to disappear
before reassigning the pair. the [updated regression](kernel-regression.log)
passed, including a forced vm loss after a disk flush. the results above
use this updated removal sequence. the integration record tests passed
five runs under the go race detector. go vet and the portable block
tests also passed.

the experiment replaces the guest kernel. the host stays up, the guest
userspace starts fresh and ordinary native processes are lost. only the
explicit ccm state and designated resources participate. replication of
the host controller, preservation of unmodified applications, zero
service interruption and physical-machine replacement remain unproven.

## tested image digests

sha256 of the extracted bzimages, in release order:

```text
75d7f9be0da1b6f6ab7715058b1bf6ad73308ce74a930b88b92d426ae0c1e3ec  vmlinuz-6.12.107+deb13-cloud-amd64
2e9bc1e2b59444b1dd0b52f2478d33cd76a9912189c53f81e6b8b2d46259a501  vmlinuz-6.12.117+deb13-cloud-amd64
```

[setup and experiment design](kernel.md)
