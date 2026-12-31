# theseus-csm

continuous systems machine is the operating system counterpart to
[theseus-ccm](https://github.com/freecomputation/theseus-ccm).

## milestone 1 · live service replacement

replace a running sequence service with a different executable while clients
remain connected. a supervisor owns the local socket and pauses dispatch
between requests. the old service exports its counter and request sequence.
the new service must import and report the same state before it receives
traffic. if validation fails, dispatch resumes on the original process.

success requires a changed service pid, an unchanged client connection,
no gaps or duplicates under concurrent load and a tested rejection path.
the supervisor and kernel remain running throughout the experiment.
