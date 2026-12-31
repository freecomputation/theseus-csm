# milestone 3 · verification

[theseus-csm 62368d1](https://github.com/freecomputation/theseus-csm/commit/62368d1b56953d43c829c252108f90ef099f9714)
and [theseus-ccm 2dc33dc](https://github.com/freecomputation/theseus-ccm/commit/2dc33dcafc5490cfc5d97103c14cbfd59b27dddc)
were tested using go 1.24.4 and qemu 10.0.13 with tcg. each trial booted
two distinct instances of linux 6.12.117+deb13-cloud-amd64 with 256 mib
each. guest a had one vcpu and b had two. see the controller output for
[budget cuts](budget.log) and [early yield](yield.log).

| accepted generation | guest | grant epoch | budget run steps | yield run steps |
| --- | --- | ---: | ---: | ---: |
| 0 | host seed | 0 | 0 | 0 |
| 1 | a | 4 | 777 | 3 |
| 2 | b | 5 | 1288 | 514 |
| 3 | a | 6 | 2181 | 1407 |
| 4 | b | 7 | 2304 | 1530 |
| 5 | b after loss of a | 9 | 4003 | 4004 |

the first three epochs exercised rejected or released grants. in both
runs the first four committed slices alternated between live kernels.
guest a then wrote the next record under epoch 8, switched drivers during
the write, flushed the disk and deliberately stopped before updating
shared memory. the controller killed that vm, waited for exit and checked
the mismatched slots. guest b resumed from generation 4 under epoch 9.
it reproduced the staged ccm bytes. each final 136-byte snapshot matched
the continuous reference in full.

## failure checks

- changing one byte of the disk mirror or memory-only application page
  prevented the guest from accepting the grant. damage was confined to
  disposable images and reversed while detached.
- the single controller rejected a second attachment while a grant was
  live. each guest rejected wrong parent digests, stale epochs, changed
  budgets and reused step requests. after planned removal qemu reported
  both devices deleted and the former guest could no longer open either
  device path. the test also checked absence while the other guest owned
  the pair.
- an earlier hotplug trial saw a published namespace size before linux
  would open the new device. the agent now waits for an actual open,
  retrying only transient errors before i/o. the logs show the corrected
  runs.
- record tests covered a wrong program, invalid checkpoint, altered
  payload, early yield, stale parent and halt. they passed three runs
  under the go race detector. go vet, the portable block tests and the
  ccm repository tests also passed.

these trials demonstrate transfer of a designated shared region and
disk contents. each attachment creates a new virtual controller. no
pending nvme commands, arbitrary ram, native processes or host kernel
were migrated. the supervisor stayed alive and made each commit decision.
the two guests used the same kernel build. replicated failover of the
supervisor and cross-os transfers remain untested.
