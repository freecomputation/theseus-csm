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
