#!/bin/sh
set -eu
cd "$(dirname "$0")"
: "${PREFIX:=$HOME/.local}"
make install PREFIX="$PREFIX"
printf 'Installed %s/bin/tfm. Make sure %s/bin is on your PATH.\n' "$PREFIX" "$PREFIX"
