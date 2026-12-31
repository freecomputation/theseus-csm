"""Single-controller, dual-kernel resource handoff experiment."""
import argparse
from hashlib import sha256
from pathlib import Path
import os
import struct
import subprocess
import tempfile

from vm import VM

SIZE = 4096
BASE = 65536
PROGRAM = bytes.fromhex("010003e8 01010001 02020000 04030200 03000100 05000002 07000000")
YIELD_PROGRAM = bytes.fromhex("010003e8 01010001 06000000 02020000 04030200 03000100 05000003 07000000")
IDENTITY = "00112233445566778899aabbccddeeff"
STALE = "stale ownership or parent"


def require(condition, detail):
    if not condition:
        raise RuntimeError(detail)


def read(path, offset):
    with path.open("rb") as f:
        f.seek(offset)
        return f.read(SIZE)


def write(path, offset, data):
    with path.open("r+b") as f:
        f.seek(offset)
        f.write(data)
        f.flush()
        os.fsync(f.fileno())


def call(vm, op, **data):
    reply = vm.send(dict(data, Op=op))
    require("ok" in reply, (vm.name, op, reply))
    return reply["ok"]


def reject(vm, op, expected, grant):
    reply = vm.send(dict(grant, Op=op))
    require(reply == {"error": expected}, ("unexpected acceptance or error", reply))


def record(gen, epoch, parent, payload, state):
    require(len(state) == 136, "bad ccm state size")
    return (b"TCSM0001"+struct.pack(">QQ", gen, epoch)+parent+
            sha256(payload).digest()+state).ljust(SIZE, b"\0")


class Trial:
    def __init__(self, root, program):
        self.root = root
        self.ram = root/"pages"
        self.disk = root/"disk"
        self.owner = None
        self.gen = self.epoch = 0
        self.grants = {}
        self.guests = []
        self.payload = os.urandom(SIZE)
        (root/"program").write_bytes(program)
        subprocess.run(["sh", "build.sh", str(root)], check=True)
        for name in ("continuous", "paced"):
            directory = root/name
            directory.mkdir(mode=0o700)
            (directory/"program").write_bytes(program)
            subprocess.run([root/"ccm", "init", directory, IDENTITY], check=True)
        self.page = record(0, 0, bytes(32), self.payload, (root/"paced/state").read_bytes())
        subprocess.run([root/"ccm", "run", root/"continuous", "10000"], check=True)
        for path, size in [(self.ram, 2 << 20), (self.disk, 8 << 20)]:
            with path.open("xb") as f:
                f.truncate(size)
        write(self.ram, 0, self.page)
        write(self.ram, 2*SIZE, self.payload)
        write(self.disk, BASE, self.page)

    def check_pair(self):
        offset = self.gen % 2 * SIZE
        require(read(self.ram, offset) == self.page, "memory parent changed")
        require(read(self.disk, BASE+offset) == self.page, "disk parent changed")
        require(read(self.ram, 2*SIZE) == self.payload, "application memory changed")

    def attach(self, target, fault=None):
        require(self.owner is None, "resource already assigned")
        for v in self.guests:
            require(not v.resources(), "devices still attached")
        self.check_pair()
        # Reserve before the first hotplug. A partial failure aborts the trial.
        self.owner = target
        if fault:
            # Faults are injected before the guest is attached, never into a
            # file being accessed by QEMU.
            path, pos, value = fault
            write(path, pos, value)
        target.attach()
        for v in self.guests:
            if v is not target:
                require(not v.resources() and call(v, "probe")=="both absent", "former owner has access")

    def detach(self):
        v = self.owner
        v.detach()
        require(call(v, "probe")=="both absent", "unplug failed")
        reject(v, "step", STALE, self.grants[v.name])
        self.check_pair()
        self.owner = None
        print("fenced", v.name, "pci=absent paths=absent replay=rejected", flush=True)

    def exercise_rejection(self, a, b):
        # Change only the disposable images, with both devices detached.
        # B must refuse each damaged input even with a valid grant digest.
        for path, pos in [(self.disk, BASE+128), (self.ram, 2*SIZE+123)]:
            original = read(path, pos)[:1]
            self.attach(b, (path, pos, bytes([original[0]^1])))
            self.epoch += 1
            c = dict(Epoch=self.epoch, Generation=0, Parent=sha256(self.page).hexdigest(), Budget=777)
            reject(b, "grant", "record mismatch", c)
            reject(b, "step", STALE, c)
            b.detach()
            require(call(b,"probe")=="both absent", "failed candidate still attached")
            self.owner = None
            write(path, pos, original)
            self.check_pair()
            print("rejected corrupt", path.name, "before execution", flush=True)
        self.attach(a)
        self.epoch += 1
        c = dict(Epoch=self.epoch, Generation=0, Parent=sha256(self.page).hexdigest(), Budget=777)
        call(a,"grant",**c)
        self.grants[a.name] = c
        reject(a,"grant",STALE,c)
        try:
            self.attach(b)
        except RuntimeError as err:
            if str(err) != "resource already assigned":
                raise
        else:
            raise RuntimeError("second attach accepted")
        call(a,"release",**c)
        self.detach()
        print("duplicate grant and concurrent attachment rejected; generation remains 0", flush=True)

    def advance(self, target, budget, crash=False, retain=False):
        if self.owner is None:
            self.attach(target)
        require(self.owner is target, "not current owner")
        self.epoch += 1
        parent = sha256(self.page)
        grant = dict(Epoch=self.epoch, Generation=self.gen, Parent=parent.hexdigest(), Budget=budget)
        previous = self.grants.get(target.name)
        if previous:
            reject(target, "grant", STALE, previous)
        reject(target, "grant", STALE, dict(grant, Parent="0"*64))
        restored = call(target, "grant", **grant)
        require(restored == {"parent": grant["Parent"], "steps":int.from_bytes(self.page[144:152],"big")},
                ("restore mismatch", restored))
        self.grants[target.name] = grant
        reject(target, "step", STALE, dict(grant, Epoch=self.epoch-1))
        reject(target, "step", STALE, dict(grant, Budget=budget+1))
        reject(target, "step", STALE, dict(grant, Parent="0"*64))
        result = call(target, "stage" if crash else "step", **grant)
        offset = (self.gen+1)%2 * SIZE
        if crash:
            require(result == "disk only", "unexpected crash point")
            target.close()
            self.guests.remove(target)
            require(target.proc.returncode != 0, "source still alive")
            self.owner = None
            self.check_pair()
            staged = read(self.disk, BASE+offset)
            require(staged != read(self.ram, offset) and staged[24:56]==parent.digest() and
                    staged[8:24]==struct.pack(">QQ", self.gen+1, self.epoch), "missing torn pair")
            self.interrupted = staged[88:224]
            print("killed", target.name, "after disk flush; unpaired generation rejected", self.gen+1, flush=True)
            return
        reject(target, "step", STALE, grant)
        if retain:
            self.check_pair()
        else:
            self.detach()
        # Only the independent reference advances here. Guest output is never
        # copied into a successor or used as reference input.
        ref = self.root/"paced"
        status = subprocess.run([self.root/"ccm", "resume", ref, str(budget)]).returncode
        require(status in (0, 10), ("ccm resume", status))
        expected = record(self.gen+1, self.epoch, parent.digest(), self.payload, (ref/"state").read_bytes())
        require(result == sha256(expected).hexdigest(), "wrong reported generation")
        require(read(self.disk, BASE+offset)==expected and read(self.ram, offset)==expected,
                "unverified successor")
        self.page = expected
        self.gen += 1
        print("commit", target.name, "epoch", self.epoch, "generation", self.gen,
              "steps", int.from_bytes(expected[144:152], "big"), "driver=v1->v2", flush=True)

    def run(self):
        try:
            for name, cores in [("a",1),("b",2)]:
                self.guests.append(VM(self.root, name, cores))
            a,b = self.guests
            for v in self.guests:
                v.boot()
                require(call(v,"probe")=="both absent", "unexpected initial device")
            require(a.ready["boot"] != b.ready["boot"], "same kernel instance")
            self.exercise_rejection(a,b)
            for v, budget in [(a,777),(b,511),(a,893),(b,123)]:
                self.advance(v,budget)
            self.advance(a,10000,crash=True)
            self.advance(b,10000)
            self.check_pair()
            final = self.page[88:224]
            require(final == self.interrupted == (self.root/"continuous/state").read_bytes()
                    and final[71]==1, "ccm lineage mismatch")
            print("pass: 136/136 bytes match uninterrupted ccm, sha256",sha256(final).hexdigest())
        except BaseException:
            for v in self.guests:
                if Path(v.log).exists():
                    print(v.name, Path(v.log).read_text(errors="replace")[-1500:])
            raise
        finally:
            for v in self.guests:
                v.close()


if __name__=="__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--yield-first", action="store_true", help="yield before the main loop")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as tmp:
        Trial(Path(tmp).resolve(), YIELD_PROGRAM if args.yield_first else PROGRAM).run()
