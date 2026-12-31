"""Read the powered-off guest's dedicated test disk independently."""
import sys

with open(sys.argv[1], "rb") as disk:
    checks = [(65536, 8192, 37)]
    if sys.argv[2] == "linux":
        checks.append((131072, 16384, 73))
    for offset, size, seed in checks:
        disk.seek(offset)
        want = bytes((i * 31 + i // 257 + seed) % 256 for i in range(size))
        if disk.read(size) != want:
            raise SystemExit(f"disk mismatch at {offset}")
        print(f"verified {size} bytes at {offset} after shutdown")
