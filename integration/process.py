"""Host-side checks for the optional native tree trial."""
from hashlib import sha256
import os
import subprocess
from handoff import call, reject, require, STALE


def extend(prefix, challenge):
    h = int(prefix,16)
    for b in challenge:
        h = ((h ^ b) * 1099511628211) % (1 << 64)
    return f"{h:016x}"


class Native:
    def __init__(self, root):
        self.data = os.urandom(8192)
        (root/"input").write_bytes(self.data)
        subprocess.run(["sh","native/build.sh",str(root)],check=True)

    def checkpoint(self, trial, vm):
        self.binding = dict(Parent=sha256(trial.page).hexdigest(),Generation=trial.gen,Epoch=trial.epoch+1)
        self.parent,self.child,fd,self.heap,self.stack = call(vm,"start").split()
        print("running native parent",self.parent,"child",self.child,"input fd",fd,flush=True)
        reject(vm,"start","already started",{})
        reject(vm,"switch","native process active",{})
        reject(vm,"dump",STALE,dict(self.binding,Parent="0"*64))
        receipt = call(vm,"dump",**self.binding)
        with trial.disk.open("rb") as f:
            f.seek(1<<20)
            head=f.read(16)
            size=int.from_bytes(head[8:],"big")
            require(head[:8]==b"TCSMIMG1" and 0<size<6<<20,"native image header")
            f.seek(1<<20)
            raw=f.read((size+16+511)&~511)
        require(sha256(raw).hexdigest()==receipt,"native image verification")
        self.binding["Receipt"]=receipt
        print("verified native image bytes",len(raw),"ccm generation",trial.gen,flush=True)

    def resume(self, vm):
        reject(vm,"restore","native image rejected",dict(self.binding,Receipt="0"*64))
        reject(vm,"restore",STALE,dict(self.binding,Parent="0"*64))
        ids=call(vm,"restore",**self.binding)
        require(ids==f"{self.parent} {self.child} offsets=1234,1234",ids)
        reject(vm,"restore","already attempted",self.binding)
        print("restored",ids,"wrong receipt, stale parent and duplicate restore rejected",flush=True)
        challenge=os.urandom(32)
        expected=" ".join([self.parent,self.child,"8192",extend(self.heap,challenge),
                           extend(self.stack,challenge),sha256(self.data+challenge).hexdigest()])
        result=call(vm,"finish",Challenge=challenge.hex())
        require(result==expected,("native output mismatch",result,expected))
        print("pass: 65536 heap and 4096 stack bytes checked by fingerprints; pipe delivered 8224 exact bytes",flush=True)
