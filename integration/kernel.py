"""Replace one Linux kernel by kexec, with optional ccm service on a peer."""
import argparse
from hashlib import sha256
import os
from pathlib import Path
import select
import subprocess
import tempfile
import time
import threading

from handoff import PROGRAM, YIELD_PROGRAM, Trial, call, reject, require
from vm import VM


def release(path):
    # x86 boot protocol kernel_version is relative to the real-mode header.
    with open(path, "rb") as f:
        f.seek(0x202)
        require(f.read(4) == b"HdrS", "expected an x86 bzImage")
        f.seek(0x20e)
        f.seek(0x200 + int.from_bytes(f.read(2), "little"))
        return f.read(256).split(b"\0")[0].split()[0].decode("ascii")


def await_transition(vm, target, deadline):
    # Do not count a peer commit until the kernel itself has logged the switch.
    while time.monotonic() < deadline:
        log = Path(vm.log).read_text(errors="replace")
        if "Starting new kernel" in log or "Linux version "+target+" " in log:
            return
        if select.select([vm.rx], [], [], 0)[0]:
            raise RuntimeError(("transition marker missing", vm.channel.read(deadline)))
        time.sleep(0.02)
    raise TimeoutError("no kernel transition marker")


class Replacement(Trial):
    native = None

    def execute(self, cores, rolling):
        old = release(os.environ["KERNEL"])
        new = release(os.environ["KERNEL_NEXT"])
        require(old != new, "two different kernel releases are required")
        subprocess.run(["sh", "prepare.sh", str(self.root)], check=True)
        main = VM(self.root, "primary", cores, upgrade=True)
        self.guests.append(main)
        if rolling:
            peer = VM(self.root, "peer", 1)
            self.guests.append(peer)
        for vm in self.guests:
            vm.boot()
            require(vm.ready["kernel"] == old, "wrong initial release")
        before = main.ready["boot"]
        pid = main.proc.pid
        print("mode", "rolling" if rolling else "direct", "vcpus", cores, "qemu pid", pid)
        reject(main, "switch", "no staged kernel", {})
        require(call(main, "invalid") == "invalid image rejected", "bad image accepted")
        require(call(main, "load") == "staged", "kernel not loaded")
        reject(main, "load", "kernel already staged", {})
        self.attach(main)
        self.epoch += 1
        grant = dict(Epoch=self.epoch, Generation=0, Parent=sha256(self.page).hexdigest(), Budget=777)
        call(main, "grant", **grant)
        reject(main, "switch", "active grant", {})
        call(main, "release", **grant)
        print("rejected unstaged switch, malformed image, double load and active-grant switch")
        self.advance(main, 777, retain=not rolling)
        if self.native:
            self.native.checkpoint(self,main)
        if rolling:
            self.attach(peer)
        expected = set() if rolling else {"ram", "disk"}
        require(main.resources() == expected, "unexpected resources before transition")
        start = time.monotonic()
        main.post({"Op":"switch"})
        deadline = start + 120
        await_transition(main, new, deadline)
        print("kernel transition observed", flush=True)
        # Watch readiness independently so a peer commit that straddles
        # the boot notification is not credited as completed beforehand.
        seen = threading.Event()
        def watch():
            if select.select([main.rx], [], [], max(0, deadline-time.monotonic()))[0]:
                arrival.append(time.monotonic()-start)
                seen.set()

        arrival = []
        watcher = threading.Thread(target=watch, daemon=True)
        watcher.start()
        commits = []
        if rolling:
            while not seen.is_set() and len(commits) < 64:
                require(time.monotonic()<deadline, "successor timed out")
                self.advance(peer, 32, retain=True)
                commits.append(time.monotonic()-start)
        watcher.join()
        require(arrival, "missing successor")
        main.ready = main.channel.read(deadline)
        ready = arrival[0]
        if rolling:
            during = [t for t in commits if t < ready]
            require(during, "peer missed transition window")
            print(f"peer completed {len(during)} commits before primary ready, "
                  f"first +{during[0]:.3f}s last +{during[-1]:.3f}s", flush=True)
        require(main.ready.get("kernel")==new and main.ready.get("boot") and
                main.ready["boot"]!=before and "csm_from="+before in main.ready["cmdline"].split(),
                ("unexpected successor",main.ready))
        require(main.resources()==expected and main.resets==0 and
                main.proc.pid==pid and main.proc.poll() is None, "machine or resource reset")
        print("successor",main.ready,"qemu pid",pid,"machine resets",main.resets)
        print(f"switch request to successor ready {ready:.3f}s")
        reject(main,"grant","wrong boot",dict(grant,Boot=before))
        reject(main,"switch","transition unavailable",{})
        self.check_pair()
        print("parent and memory-only payload unchanged; prior boot rejected")
        if rolling:
            self.detach()
        if self.native:
            self.native.resume(main)
        self.advance(main, 10000)
        self.check_pair()
        final = self.page[88:224]
        require(final[71]==1 and final==(self.root/"continuous/state").read_bytes(), "ccm mismatch")
        print("pass: 136/136 bytes match continuous ccm, sha256",sha256(final).hexdigest())

    def run_switch(self, cores, rolling):
        try:
            self.execute(cores, rolling)
        finally:
            for v in self.guests:
                v.close()
                lines = Path(v.log).read_text(errors="replace").splitlines()
                if len(lines) and v.name=="primary":
                    for line in lines:
                        if "Starting new kernel" in line or "Linux version " in line:
                            print("serial",line)
                    if not self.page[159]:
                        print("\n".join(lines[-12:]))


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--rolling",action="store_true")
    parser.add_argument("--cores",type=int,choices=(1,2,4),default=1)
    parser.add_argument("--native",action="store_true")
    args=parser.parse_args()
    if args.rolling and args.native:
        parser.error("native restore requires the same ccm parent across direct kexec")
    with tempfile.TemporaryDirectory() as tmp:
        trial=Replacement(Path(tmp).resolve(),YIELD_PROGRAM if args.rolling else PROGRAM)
        if args.native:
            from process import Native
            trial.native=Native(trial.root)
        trial.run_switch(args.cores,args.rolling)
