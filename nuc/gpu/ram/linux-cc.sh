#!/bin/sh
# Mac cross-linker for a temporary x64 userspace with glibc 2.36.
set -eu
exec zig cc -target x86_64-linux-gnu.2.36 "$@"
