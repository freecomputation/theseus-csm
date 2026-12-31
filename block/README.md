# theseus-csm · milestone 2

the target is a live user-space virtual block driver handoff. a stable
supervisor keeps the client endpoint and open backing store. the driver
owns the current transfer, including its request handle, progress, pending
write bytes or partial read result and cumulative device counters.

## acceptance criteria

- switch between distinct driver processes partway through both a write
  and a read. verify the same request finishes under its original handle.
- preserve queued traffic, device capacity, contents, progress and counters.
  inspect the backing store at the handoff and compare all final bytes.
- validate the candidate before transferring authority. reject an invalid
  candidate without discarding the active transfer. fail closed if the
  active process dies with uncertain pending work.
- run against a linux kernel block frontend and exercise the portable
  path in netbsd. keep the guest kernel and endpoint running throughout.

the replacement boundary is between chunks of one outstanding block
request. individual backing-store system calls must finish before handoff.
