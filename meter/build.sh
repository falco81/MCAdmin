#!/bin/bash
# Compile the meter, the small program that runs inside of the game and measures blocks and creatures.
#
#   meter/build.sh [ASM.jar]
#
# Needs javac 9 to 21 and the library ASM 9 (package libasm-java, or asm-9.*.jar from https://asm.ow2.io).
# The result meter/meter.jar is a part of the repository, so ordinary builds need no Java.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"
asm=$(readlink -f "${1:-/usr/share/java/asm.jar}")
[ -f "$asm" ] || { echo "ASM was not found, give its path" >&2; exit 1; }
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
mkdir -p "$out"/{classes,inner,jar/inner}
javac -nowarn -Xlint:-options --release 8 -d "$out/classes" src/mcadmin/meter/*.java
javac -nowarn -Xlint:-options --release 8 -cp "$asm" -d "$out/inner" src/mcadmin/inner/*.java
( cd "$out/inner" && unzip -qo "$asm" 'org/objectweb/asm/*.class' )
cp -r "$out/classes/." "$out/jar/"
( cd "$out/inner" && find . -name '*.class' | while read -r f; do mkdir -p "../jar/inner/$(dirname "$f")"; cp "$f" "../jar/inner/${f%.class}.bin"; done )
cp ASM-LICENSE.txt "$out/jar/"
find "$out/jar" -exec touch -d 2020-01-01T00:00:00Z {} +
jar --create --date=2020-01-01T00:00:02Z --file meter.jar --manifest manifest -C "$out/jar" .
ls -l meter.jar
