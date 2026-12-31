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
