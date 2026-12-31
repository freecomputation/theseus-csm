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

## run the trials

use the [milestone 3 prerequisites](README.md#run) and two trusted linux
amd64 bzimages with distinct release strings. the source also needs
kexec_file_load and permission to load the chosen image under its kernel
policy. the tested guest kernels have built-in nvme, virtio console and
pci hotplug. do not substitute a host disk. all disks and shared pages
are created in a temporary directory.

from the repository root:

```sh
export KERNEL=/absolute/path/to/source-bzImage
export KERNEL_NEXT=/absolute/path/to/target-bzImage
export BUSYBOX=/absolute/path/to/static-busybox
make kernel-switch
```

for the reverse direction, run from integration/:

```sh
env KERNEL="$KERNEL_NEXT" KERNEL_NEXT="$KERNEL" python3 -u kernel.py --cores 2
```

the primary has 512 mib of ram. the optional peer has 256 mib. the runner
creates a clean target initramfs and a source initramfs containing the
target image and initramfs. only the source gets the transition flag.
the guest init accepts fixed operations on a private virtio pipe. it never
accepts a kernel path or command line from the controller. kexec runs only
inside that guest. a failed load leaves the original guest available.
after transfer of control a failed target boot aborts the experiment.
there is no automatic rollback to a previous kernel.

## checks at the transition

the source rejects an unstaged switch, tests a malformed file, stages the
real image once and refuses to switch during an active grant. the guest
checks the kernel's loaded flag before switching. the harness waits for
a kernel serial marker. the new init must report the expected release
from the target image header, a different boot id and the predecessor's
id in its command line. qmp must report the original device assignment
with no reset. the qemu process and control pipes are retained.

every operation now carries a boot id. the agent also checks the other
shared record slot before accepting a generation. this matters when a
new init has lost the old in-process epoch counter. a higher generation
in the other slot blocks a rollback, even if that newer record is damaged.
an ambiguous state needs controller intervention.

direct mode leaves the same two pci devices attached while one kernel
quiesces and the next probes them. no open request crosses kexec. the
successor validates the checkpoint, disk mirror and the separate shared
application page before advancing. physical devices, arbitrary process
address spaces, open sockets and the guest's ordinary ram are outside
the contract.

rolling mode detaches both resources from the primary and assigns them to
the peer before the switch. after the serial marker, the peer executes
bounded 32-instruction slices until the successor reports ready, up to 64
slices. the controller independently watches the ready pipe and requires
at least one complete peer commit before that notification. a slice still
in progress can finish before ownership returns. this checks useful work
during the transition. it does not establish uninterrupted request service.
