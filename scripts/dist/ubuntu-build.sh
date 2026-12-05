#!/bin/sh
# ubuntu-build.sh: the Linux release build, run as root in an ubuntu:22.04 container.
#
#   docker run --rm -v "$PWD:/src" -e MARMOT_COMMIT -e MARMOT_DATE ubuntu:22.04 \
#       sh /src/scripts/dist/ubuntu-build.sh VERSION
#
# Installs the build tools and Go (GO_VERSION, default go1.27.4), then runs build.sh in /src.
# Ubuntu 22.04 has glibc 2.35. The binaries it builds, and the LLVM release tools, need
# glibc 2.34 or newer. The other environment variables of build.sh pass
# through, and MARMOT_LLVM_CACHE can name a mounted cache for the LLVM download.
# At the end, the files written in /src go back to the owner of /src.
set -eu
VERSION=$1
GO_VERSION=${GO_VERSION:-go1.27.4}
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq --no-install-recommends \
	cmake ninja-build g++ make zlib1g-dev libzstd-dev xz-utils curl ca-certificates >/dev/null
case $(uname -m) in
x86_64) goarch=amd64 ;;
aarch64) goarch=arm64 ;;
*) echo "ubuntu-build.sh: no Go for $(uname -m)" >&2; exit 1 ;;
esac
curl -fsSL "https://go.dev/dl/$GO_VERSION.linux-$goarch.tar.gz" | tar -xz -C /usr/local
export PATH=/usr/local/go/bin:$PATH GOCACHE=/tmp/gocache GOMODCACHE=/tmp/gomod GOTOOLCHAIN=local
owner=$(stat -c %u:%g /src)
status=0
(cd /src && scripts/dist/build.sh "$VERSION") || status=$?
chown -R "$owner" /src/build /src/dist 2>/dev/null || true
if [ -n "${MARMOT_LLVM_CACHE:-}" ]; then chown -R "$owner" "$MARMOT_LLVM_CACHE" 2>/dev/null || true; fi
exit $status
