# theseus-csm · milestone 4

replace the running linux kernel inside one qemu vm with a distinct
release using kexec. keep qemu and the controller alive. preserve the
theseus-ccm computation and its designated storage across the switch.

## acceptance criteria

- prove a changed guest kernel release and boot id with a stable qemu
  process, a transition marker and no machine reset.
- keep ivshmem and nvme attached for a direct switch. recover the exact
  parent record after the guest restarts and complete the computation.
- in a rolling trial, use milestone 3 ownership transfer to advance ccm
  on a second guest while the first changes kernels, then return ownership.
- reject invalid images, a switch with outstanding authority and stale
  commands from the previous boot. compare every generation and the final
  checkpoint against independent ccm runs.

this is a warm guest kernel replacement. ordinary guest processes do not
survive kexec. native process continuity remains a separate milestone.
