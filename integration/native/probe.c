// Native workload. No checkpoint library, signal handler or restart path.
#define _GNU_SOURCE
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <sys/random.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <unistd.h>
#include <fcntl.h>
#include <errno.h>

#define MUST(x) do { if (!(x)) _exit(__LINE__); } while (0)

static uint64_t fold(uint64_t h, const unsigned char *p, size_t size) {
    while (size--) h = (h ^ *p++) * UINT64_C(1099511628211);
    return h;
}

static void randomize(unsigned char *p, size_t size) {
    while (size) {
        ssize_t n = getrandom(p, size, 0);
        MUST(n > 0);
        p += n;
        size -= n;
    }
}

static void sendall(int fd, const unsigned char *p, size_t size) {
    while (size) {
        ssize_t n = write(fd, p, size);
        MUST(n > 0);
        p += n;
        size -= n;
    }
}

int main(void) {
    int once = open("/work/started", O_CREAT|O_EXCL|O_WRONLY, 0600);
    MUST(once >= 0);
    close(once);
    int pipefd[2];
    MUST(pipe(pipefd) == 0);
    pid_t child = fork();
    MUST(child >= 0);
    if (child == 0) {
        close(pipefd[1]);
        int out = open("/work/output", O_WRONLY|O_CREAT|O_EXCL, 0600);
        MUST(out >= 0);
        MUST(dup2(pipefd[0], 0) == 0 && dup2(out, 1) == 1);
        close(pipefd[0]);
        close(out);
        execl("/busybox", "cat", (char *)NULL);
        _exit(127);
    }
    close(pipefd[0]);
    unsigned char stack[4096], data[8192], challenge[32];
    unsigned char *heap = malloc(65536);
    MUST(heap);
    randomize(stack, sizeof(stack));
    randomize(heap, 65536);
    int src = open("/input", O_RDONLY);
    MUST(src >= 0 && read(src, data, 1234) == 1234);
    sendall(pipefd[1], data, 1234);
    struct stat st;
    while (stat("/work/output", &st) || st.st_size != 1234) usleep(20000);
    FILE *f = fopen("/work/ready.tmp", "wx");
    MUST(f);
    fprintf(f, "%d %d %d %016llx %016llx\n", getpid(), child, src,
        (unsigned long long)fold(1, heap, 65536),
        (unsigned long long)fold(2, stack, sizeof(stack)));
    MUST(fclose(f) == 0 && rename("/work/ready.tmp", "/work/ready") == 0);
    while (access("/challenge", F_OK)) usleep(25000);
    int fd = open("/challenge", O_RDONLY);
    MUST(fd >= 0 && read(fd, challenge, sizeof(challenge)) == sizeof(challenge));
    MUST(lseek(src, 0, SEEK_CUR) == 1234);
    MUST(read(src, data, sizeof(data)-1234) == sizeof(data)-1234);
    sendall(pipefd[1], data, sizeof(data)-1234);
    sendall(pipefd[1], challenge, sizeof(challenge));
    close(pipefd[1]);
    int status;
    MUST(waitpid(child, &status, 0) == child && status == 0);
    f = fopen("/work/done.tmp", "wx");
    MUST(f);
    fprintf(f, "%d %d %lld %016llx %016llx\n", getpid(), child,
        (long long)lseek(src,0,SEEK_CUR),
        (unsigned long long)fold(fold(1, heap, 65536), challenge, sizeof(challenge)),
        (unsigned long long)fold(fold(2, stack, sizeof(stack)), challenge, sizeof(challenge)));
    MUST(fclose(f) == 0 && rename("/work/done.tmp", "/work/done") == 0);
    return 0;
}
