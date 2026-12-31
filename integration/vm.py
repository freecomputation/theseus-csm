"""Isolated QEMU guests with private control pipes, no network or host disks."""
import json
import os
from pathlib import Path
import select
import subprocess
import time


class Lines:
    def __init__(self, fd):
        self.fd = fd
        self.data = b""

    def read(self, deadline):
        while b"\n" not in self.data:
            if not select.select([self.fd], [], [], max(0, deadline-time.monotonic()))[0]:
                raise TimeoutError("guest or monitor stopped responding")
            part = os.read(self.fd, 65536)
            if not part:
                raise EOFError("guest monitor closed")
            self.data += part
        raw, self.data = self.data.split(b"\n", 1)
        return json.loads(raw)


class VM:
    def __init__(self, root, name, cores, upgrade=False):
        self.name = name
        self.root = Path(root)
        path = str(self.root/name)
        for suffix in [".in", ".out"]:
            os.mkfifo(path+suffix, 0o600)
        self.tx = os.open(path+".in", os.O_RDWR)
        self.rx = os.open(path+".out", os.O_RDWR)
        self.channel = Lines(self.rx)
        self.log = path+".log"
        self.deleted = set()
        self.resets = 0
        initrd = "transition" if upgrade else "initrd"
        extra = " csm_transition=enabled loglevel=7" if upgrade else ""
        cmd = [os.environ.get("QEMU", "qemu-system-x86_64"), "-accel", "tcg",
               "-cpu", "max", "-smp", str(cores), "-m", "512M" if upgrade else "256M", "-nodefaults",
               "-nic", "none", "-display", "none", "-no-reboot", "-qmp", "stdio",
               "-serial", "file:"+self.log, "-kernel", os.environ["KERNEL"],
               "-initrd", str(self.root/initrd), "-append",
               "console=ttyS0 quiet panic=-1 random.trust_cpu=on"+extra,
               "-device", "virtio-serial-pci,addr=03.0",
               "-chardev", "pipe,id=control,path="+path,
               "-device", "virtserialport,chardev=control,name=csm.control"]
        self.proc = subprocess.Popen(cmd, stdin=subprocess.PIPE, stdout=subprocess.PIPE)
        self.monitor = Lines(self.proc.stdout.fileno())

    def boot(self):
        assert_ready = self.monitor.read(time.monotonic()+20)
        if 'QMP' not in assert_ready:
            raise RuntimeError(assert_ready)
        self.qmp("qmp_capabilities")
        self.ready = self.channel.read(time.monotonic()+100)
        if not self.ready.get("boot"):
            raise RuntimeError(self.ready)
        print("boot", self.name, self.ready, flush=True)

    def post(self, request):
        raw = json.dumps({"Boot":self.ready["boot"], **request}).encode()+b"\n"
        if os.write(self.tx, raw) != len(raw):
            raise IOError("short command")

    def send(self, request):
        self.post(request)
        return self.channel.read(time.monotonic()+40)

    def receive(self, deadline):
        msg = self.monitor.read(deadline)
        if msg.get("event") == "RESET":
            self.resets += 1
        if msg.get("event") == "DEVICE_DELETED":
            self.deleted.add(msg["data"].get("device"))
        return msg

    def qmp(self, command, **args):
        raw = json.dumps({"execute": command, "arguments": args}).encode()+b"\n"
        self.proc.stdin.write(raw)
        self.proc.stdin.flush()
        deadline = time.monotonic()+30
        while True:
            msg = self.receive(deadline)
            if "error" in msg:
                raise RuntimeError((command, msg))
            if "return" in msg:
                return msg["return"]

    def resources(self):
        return {dev["qdev_id"] for bus in self.qmp("query-pci")
                for dev in bus["devices"] if dev["qdev_id"] in ("ram", "disk")}

    def attach(self):
        self.qmp("object-add", **{"qom-type":"memory-backend-file", "id":"pages",
                 "mem-path": str(self.root/"pages"), "size": 2 << 20, "share": True})
        self.qmp("device_add", driver="ivshmem-plain", id="ram", memdev="pages", addr="05.0")
        self.qmp("blockdev-add", **{"driver":"raw", "node-name":"store",
                 "file":{"driver":"file", "filename":str(self.root/"disk")}})
        self.qmp("device_add", driver="nvme", id="disk", drive="store", serial="csm3", addr="06.0")
        if self.resources() != {"ram", "disk"}:
            raise RuntimeError("partial attach")

    def detach(self):
        status = self.send({"Op":"drain"})
        if status != {"ok":"drained"}:
            raise RuntimeError(("nvme drain failed", status))
        self.deleted.clear()
        for name in ["disk", "ram"]:
            self.qmp("device_del", id=name)
            deadline = time.monotonic()+30
            while name not in self.deleted:
                self.receive(deadline)
        if self.resources():
            raise RuntimeError("source still has pci devices")
        self.qmp("blockdev-del", **{"node-name":"store"})
        self.qmp("object-del", id="pages")

    def close(self):
        if self.proc.poll() is None:
            self.proc.kill()
        self.proc.wait(timeout=20)
        self.proc.stdin.close()
        self.proc.stdout.close()
        os.close(self.tx)
        os.close(self.rx)
