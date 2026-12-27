/* The signed starter of Mini Host: becomes the program in its first argument, with the other arguments.
 * The permissions of a job hang on the bytes and the signature of this program: a change here can cost them all.
 * What you allow it holds for each program that it starts, and any program of yours can ask it to start one.
 * So Full Disk Access for this file is Full Disk Access for all of them.
 * No shell and no search in PATH: only an absolute path starts. */
#include <errno.h>
#include <stdio.h>
#include <string.h>
#include <unistd.h>

int main(int argc, char **argv) {
  if (argc < 2 || argv[1][0] != '/') {
    fputs("minihost starter: the first argument must be the absolute path of a program\n", stderr);
    return 64;
  }
  execv(argv[1], argv + 1);
  int why = errno;
  fprintf(stderr, "minihost starter: cannot start %s: %s\n", argv[1], strerror(why));
  return why == ENOENT ? 127 : 126;
}
