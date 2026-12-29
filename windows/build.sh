#!/bin/sh
# Builds the app and, where NSIS is installed, its installer into dist/.
set -e
cd "$(dirname "$0")"
go run github.com/tc-hib/go-winres@latest make --arch amd64
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o dist/DownloadTracker.exe .
if command -v makensis >/dev/null; then makensis -V2 -WX installer/setup.nsi; fi
