/* Freestanding amd64 image. Only the adapters and ELF note vary by OS. */
#ifdef NETBSD
.section .note.netbsd.ident,"a",@note
.balign 4
.long 7,4,1
.asciz "NetBSD"
.balign 4
.long 700000000
#endif

.bss
.balign 4096
frame: .skip 4096
data:  .skip 4096
stack: .skip 4096
continuous: .skip 4096

.text
.global _start
_start:
    mov (%rsp),%rax
    dec %rax
    mov %rax,continuous
    xor %edi,%edi
    mov $frame,%esi
    mov $12288,%edx
    call read_exact
    /* Never use an unchecked image address for control flow. */
    mov frame+8,%r15
    cmp $5,%r15
    ja fail
    cmp frame+72,%r15
    jne fail
    lea 1(%r15),%rax
    shl $8,%rax
    add $_start,%rax
    cmp frame+16,%rax
    jne fail
    cmpq $stack+4080,frame+24
    jne fail
    cmpq $data,frame+32
    jne fail
    cmpq $stack+4088,frame+40
    jne fail
    mov frame+32,%rbx
    mov frame+40,%rbp
    mov frame+48,%r12
    mov frame+56,%r13
    mov frame+64,%r14
    mov frame+24,%rsp
    jmp *%rax

/* A call captures the real next instruction. The uninterrupted path
   skips the checkpoint without exporting or reloading any registers. */
.macro slice n
    .org 256*\n
    call tick
    cmpq $0,continuous
    jne 1f
    jmp 2f
    .org 256*(\n+1)-5
2:  call save
1:
.endm
slice 1
slice 2
slice 3
slice 4
slice 5
.org 1536
    call tick
    jmp last
.org 1792-5
last: call save
    jmp fail

save:
    pop %rax
    movq $0,-8(%rsp)
    mov %r15,frame+8
    mov %rax,frame+16
    mov %rsp,frame+24
    mov %rbx,frame+32
    mov %rbp,frame+40
    mov %r12,frame+48
    mov %r13,frame+56
    mov %r14,frame+64
    mov %r15,frame+72
    mov $1,%edi
    mov $frame,%esi
    mov $12288,%edx
    /* Keep transport calls off the exported stack. */
    mov $continuous+4096,%esp
    call write_exact
    xor %edi,%edi
    jmp quit

tick:
    mov $3,%edi
    call position
    cmp $-29,%rax                 /* normalized ESPIPE */
    jne fail
    mov $3,%edi
    lea 64(%rbx,%r15,8),%rsi
    mov $8,%edx
    call read_exact
    xor 64(%rbx,%r15,8),%r12
    rol $9,%r12
    add %r12,%r13
    xor %r13,8(%rsp)
    add 8(%rsp),%r14
    rol $7,%r14
    xor %r14,(%rbp)
    mov (%rbp),%rax
    add 256(%rbx),%rax
    mov %rax,256(%rbx)
    lea 128(%rbx,%r15,8),%rsi
    mov %rax,(%rsi)
    mov $4,%edi
    mov $8,%edx
    call write_exact
    inc %r15
    mov $4,%edi
    call position
    lea (,%r15,8),%rdx
    cmp %rax,%rdx
    jne fail
    /* Clear scratch return addresses inside the mapped stack. */
    movq $0,-8(%rsp)
    ret

/* All adapters take logical descriptors and return negative errno.
   Fixed widths are part of the task contract. Short I/O aborts. */
.org 2144
read_exact:
    mov %rdx,%r8
#ifdef NETBSD
    mov $3,%eax
    syscall
    jc fail
#else
    xor %eax,%eax
    syscall
#endif
    cmp %r8,%rax
    jne fail
    ret
.org 2176
write_exact:
    mov %rdx,%r8
#ifdef NETBSD
    mov $4,%eax
    syscall
    jc fail
#else
    mov $1,%eax
    syscall
#endif
    cmp %r8,%rax
    jne fail
    ret
.org 2208
position:
    xor %esi,%esi
#ifdef NETBSD
    xor %edx,%edx
    mov $1,%r10d
    mov $199,%eax
    syscall
    jnc 1f
    neg %rax
1:
#else
    mov $1,%edx
    mov $8,%eax
    syscall
#endif
    ret
.org 2256
fail:
    mov $90,%edi
quit:
#ifdef NETBSD
    mov $1,%eax
#else
    mov $60,%eax
#endif
    syscall
    ud2
