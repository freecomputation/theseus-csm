"""Replace one Linux kernel by kexec, with optional ccm service on a peer."""
import argparse
from hashlib import sha256
import os
from pathlib import Path
import select
import subprocess
import tempfile
import time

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
        if rolling:
            self.attach(peer)
        expected = set() if rolling else {"ram", "disk"}
        require(main.resources() == expected, "unexpected resources before transition")
        start = time.monotonic()
        main.post({"Op":"switch"})
        deadline = start + 120
        await_transition(main, new, deadline)
        print("kernel transition observed", flush=True)
        if rolling:
            self.advance(peer, 511)
            elapsed = time.monotonic()-start
            require(not select.select([main.rx], [], [], 0)[0], "peer missed transition window")
            print(f"peer committed before primary ready at +{elapsed:.3f}s", flush=True)
        main.ready = main.channel.read(deadline)
        ready = time.monotonic()-start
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
    args=parser.parse_args()
    with tempfile.TemporaryDirectory() as tmp:
        Replacement(Path(tmp).resolve(),YIELD_PROGRAM if args.rolling else PROGRAM).run_switch(args.cores,args.rolling)
