"""Single-writer handoff between two live guests on private raw storage."""
from hashlib import sha256
from pathlib import Path
import argparse
import os
import model
import select
import struct
import subprocess
import tempfile
import time
from contextlib import ExitStack, contextmanager

from handoff import PROGRAM, IDENTITY, STALE, record, require, write, read, SIZE

SYSTEMS = ("linux", "netbsd")


class Guest:
    def __init__(self, root, system, cores):
        self.name = system
        self.buffer = b""
        self.log = bytearray()
        cmd = [os.environ.get("QEMU","qemu-system-x86_64"), "-accel","tcg",
               "-cpu","max","-smp",str(cores),"-m","512", "-display","none",
               "-nic","none","-monitor","none","-serial","stdio","-no-reboot",
               "-drive",f"file={root}/disk,if=none,id=data,format=raw",
               "-device","nvme,drive=data,serial=csm6,share-rw=on"]
        if system == "linux":
            cmd += ["-kernel",os.environ["KERNEL"],"-initrd",str(root/"initrd"),
                    "-append","console=ttyS0 quiet panic=-1 random.trust_cpu=on"]
        else:
            cmd += ["-cdrom",os.environ["BOOT_ISO"],"-boot","d","-device","usb-ehci,id=ehci",
                    "-drive",f"file={root}/root.img,if=none,id=stick,format=raw,snapshot=on",
                    "-device","usb-storage,bus=ehci.0,drive=stick"]
        self.p = subprocess.Popen(cmd,stdin=subprocess.PIPE,stdout=subprocess.PIPE,
                                  stderr=subprocess.STDOUT)

    def close(self):
        if self.p.poll() is None:
            self.p.kill()
        self.p.wait()
        self.p.stdin.close()
        self.p.stdout.close()

    def expect(self, expected, timeout=40):
        deadline = time.monotonic()+timeout
        while True:
            if b"\n" not in self.buffer:
                if select.select([self.p.stdout],[],[],max(0,deadline-time.monotonic()))[0]:
                    data = os.read(self.p.stdout.fileno(),4096)
                    if data:
                        self.log.extend(data)
                        self.buffer += data
                        continue
                raise RuntimeError((self.name,expected,self.log[-900:]))
            line,self.buffer = self.buffer.split(b"\n",1)
            line = line.strip().decode(errors="replace")
            if line.startswith("csm-"):
                require(line==expected,(self.name,expected,line))
                return
            if line.startswith("Linux ") or "NetBSD " in line and "(GENERIC)" in line:
                print(line)

    def send(self, gen, digest, expected):
        self.p.stdin.write(f"{gen} {digest}\n".encode())
        self.p.stdin.flush()
        self.expect(expected)


@contextmanager
def boot(root, cores):
    with ExitStack() as stack:
        guests = []
        for name in SYSTEMS:
            vm = Guest(root,name,cores)
            stack.callback(vm.close)
            guests.append(vm)
        for vm in guests:
            vm.expect("csm-ready "+vm.name,150)
        yield guests


def faults(root, native=False):
    # Seed all damage before either VM opens the disk. Each pair of slots
    # is a separate negative test. No data may be published in this run.
    disk = root/"disk"
    with disk.open("wb") as f:
        f.truncate(8<<20)
    initial = root/"initial"
    initial.mkdir()
    (initial/"program").write_bytes(PROGRAM)
    subprocess.run([root/"ccm","init",initial,IDENTITY],check=True)
    checks = []
    for g in (0,2,4):
        payload = (b"CSMFILE1"+struct.pack(">II",13+32*g,0o640)).ljust(SIZE,b"\0")
        if native:
            frame = bytearray(model.initial(g))
            if g==0:
                frame[16] ^= 1  # non-entry address with a valid digest
            elif g==2:
                frame[24] ^= 8  # wrong stack pointer with a valid digest
            payload = model.manifest(payload,frame,bytes(32))
            if g==4:
                frame[SIZE+256] ^= 1  # mapping changed after binding
            p = record(g,g,bytes(32),payload,(initial/"state").read_bytes())
            owner = (g//2)%2
            p = p[:224]+bytes([owner+1])+p[225:]
            write(disk,(g+1)<<20,p+p+payload+frame)
            checks.append((g,sha256(p).hexdigest(),owner))
            continue
        p = record(g,g,bytes(32),payload,(initial/"state").read_bytes())
        p = p[:224]+b"\x01"+p[225:]
        data = bytearray(p+p+payload)
        if g==0:
            data[SIZE+88] ^= 1
        elif g==2:
            data[2*SIZE+272] ^= 1
        else:
            write(disk,(g+2)<<20,b"TCSM")
        write(disk,(g+1)<<20,data)
        checks.append((g,sha256(p).hexdigest(),STALE if g==4 else "record mismatch"))
    before = sha256(disk.read_bytes()).digest()
    with boot(root,1) as guests:
        if native:
            for g,digest,owner in checks:
                guest = guests[owner]
                guest.send(g,digest,"csm-error invalid native continuation")
                print(guest.name,"rejected",("invalid pc","invalid sp","altered data")[g//2])
        else:
            for guest in guests:
                for g,digest,error in checks:
                    guest.send(g,digest,"csm-error "+error)
                print(guest.name,"rejected damaged mirror, altered pipe and occupied successor")
    require(sha256(disk.read_bytes()).digest()==before,"fault trial mutated disk")
    print("pass: full fault disk unchanged")


def trial(root, first, native=False):
    disk = root/"disk"
    with disk.open("wb") as f:
        f.truncate(8<<20)
    paced, continuous = root/f"paced{first}",root/f"continuous{first}"
    for folder in (paced,continuous):
        folder.mkdir()
        (folder/"program").write_bytes(PROGRAM)
        subprocess.run([root/"ccm","init",folder,IDENTITY],check=True)
    subprocess.run([root/"ccm","run",continuous,"10000"],check=True)
    content = bytearray(os.urandom(256))
    pending = os.urandom(32)
    frame = model.initial() if native else b""
    final = frame
    if native:
        for _ in range(6):
            final = model.tick(final)
        final = sha256(final).digest()
    def image(cursor):
        return (b"CSMFILE1"+struct.pack(">II",cursor,0o640)+content+pending).ljust(SIZE,b"\0")
    def page(gen, parent, payload):
        p = record(gen,gen,parent,payload,(paced/"state").read_bytes())
        return p[:224]+bytes([first+1])+p[225:]
    resources = model.manifest(image(13),frame,final)
    p = page(0,bytes(32),resources)
    write(disk,1<<20,p+p+resources+frame)
    journal = [p+p+resources+frame]
    with boot(root,1+first) as guests:
        print("both ready, starting on",SYSTEMS[first],"vcpus each",1+first)
        for g in range(6):
            actor = guests[(g+first)%2]
            peer = guests[1-(g+first)%2]
            digest = sha256(p)
            if g == 0:
                peer.send(g,digest.hexdigest(),"csm-error wrong owner")
                actor.send(g,"0"*64,"csm-error "+STALE)
            budget = 777 if g<5 else 10000
            rc = subprocess.run([root/"ccm","resume",paced,str(budget)]).returncode
            require(rc in (0,10),rc)
            pos = 13+32*g
            content[pos:pos+32] = pending
            pending = sha256((paced/"state").read_bytes()).digest() if g<5 else b""
            if native:
                frame = model.tick(frame)
            resources = model.manifest(image(pos+32),frame,final)
            p = page(g+1,digest.digest(),resources)
            actor.send(g,digest.hexdigest(),"csm-commit "+sha256(p).hexdigest())
            actor.send(g,digest.hexdigest(),"csm-error "+STALE)
            base = (g+2)<<20
            require([read(disk,base+i*SIZE) for i in range(3)]==[p,p,resources],"journal mismatch")
            if native:
                require(b"".join(read(disk,base+i*SIZE) for i in range(3,6))==frame,"native mismatch")
                print("native",actor.name,"rip",hex(struct.unpack_from("<Q",frame,16)[0]),
                      "image bytes verified",len(frame))
            journal.append(p+p+resources+frame)
            require(all(vm.p.poll() is None for vm in guests),"guest exited")
            print("commit",g+1,actor.name,"cursor",pos+32,"queued",len(pending),"driver v1 -> v2")
        require(p[88:224]==(continuous/"state").read_bytes() and p[159]==1,"ccm mismatch")
        raw = disk.read_bytes()
        for i,entry in enumerate(journal,1):
            start = i<<20
            require(raw[start:start+len(entry)]==entry,"historical record changed")
        if native:
            print("pass: native uninterrupted and resumed digest",final.hex())
        print("pass: wrong owner, wrong digest and replay rejected, file and pipe verified")
        print("pass: 136/136 continuous ccm bytes",sha256(p[88:224]).hexdigest())


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--native",action="store_true")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp).resolve()
        (root/"program").write_bytes(PROGRAM)
        subprocess.run(["sh","bridge/build.sh",root,"native" if args.native else "base"],check=True)
        faults(root,args.native)
        for first in range(2):
            trial(root,first,args.native)
