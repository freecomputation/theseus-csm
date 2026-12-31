"""Independent byte-level reference for the cooperative amd64 task."""
from hashlib import sha256
import os
import struct

PAGE = 4096
MASK = (1 << 64)-1


def rotate(x, bits):
    x &= MASK
    return ((x << bits) | (x >> (64-bits))) & MASK


def initial(g=0):
    frame = bytearray(os.urandom(3*PAGE))
    struct.pack_into("<8s5Q",frame,0,b"CSMAMD01",g,0x401100+256*g,
                     0x406ff0,0x405000,0x406ff8)
    struct.pack_into("<Q",frame,72,g)
    return bytes(frame)


def tick(frame):
    out = bytearray(frame)
    a,b,c,g = struct.unpack_from("<4Q",frame,48)
    x,y = struct.unpack_from("<QQ",frame,len(frame)-16)
    value = struct.unpack_from("<Q",frame,PAGE+8*g)[0]
    total = struct.unpack_from("<Q",frame,PAGE+256)[0]
    a = rotate(a ^ value,9)
    b = (b+a) & MASK
    x ^= b
    c = rotate(c+x,7)
    y ^= c
    total = (total+y) & MASK
    struct.pack_into("<QQ",out,8,g+1,0x401100+256*(g+1))
    struct.pack_into("<4Q",out,48,a,b,c,g+1)
    struct.pack_into("<Q",out,PAGE+64+8*g,value)
    struct.pack_into("<Q",out,PAGE+128+8*g,total)
    struct.pack_into("<Q",out,PAGE+256,total)
    struct.pack_into("<4Q",out,len(out)-32,0,0,x,y)
    return bytes(out)


def manifest(payload, frame, final):
    if not frame:
        return payload
    return payload[:320]+b"CSMTASK1"+sha256(frame).digest()+final+payload[392:]
