#!/bin/sh
set -eu
cd "$(dirname "$0")"
object=$(mktemp)
trap 'rm -f "$object"' EXIT
"${CLANG:-clang}" --target=aarch64-pc-windows-msvc -ffreestanding -fshort-wchar -fno-stack-protector \
  -Wall -Wextra -Werror -Os -c menu.c -o "$object"
"${LLD_LINK:-lld-link}" /machine:arm64 /subsystem:efi_application /entry:efi_main /nodefaultlib \
  /timestamp:0 "/out:menu.efi" "$object"
