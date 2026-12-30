#!/bin/sh
# Сборка: sh build.sh TabbyMacro.exe. Нужны Go и go-winres (github.com/tc-hib/go-winres). Код программы лежит в macro/.
set -e
out="${1:-TabbyMacro.exe}"
case "$out" in
/* | [A-Za-z]:*) ;;
*) out="$(pwd)/$out" ;;
esac
cd "$(dirname "$0")/macro"
go-winres make --in winres.json --arch amd64 --out rsrc
GOOS=windows GOARCH=amd64 go build -trimpath -tags kit -ldflags "-H windowsgui -s -w" -o "$out" .
