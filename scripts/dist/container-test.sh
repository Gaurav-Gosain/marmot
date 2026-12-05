#!/bin/sh
# container-test.sh: run smoke.sh for a release tarball in a new container that has only Go.
#
#   scripts/dist/container-test.sh dist/marmot-VERSION-linux-ARCH.tar.xz [IMAGE]
#
# IMAGE defaults to docker.io/library/golang:1.27-bookworm. CONTAINER picks the engine
# (default: podman, else docker). The image has no xz, so the tar goes in on stdin,
# decompressed here. The container has no network and is removed at the end.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
tarball=$1
[ -f "$tarball" ] || { echo "container-test: no file $tarball" >&2; exit 2; }
image=${2:-docker.io/library/golang:1.27-bookworm}
engine=${CONTAINER:-$(command -v podman >/dev/null 2>&1 && echo podman || echo docker)}
set --
# Rootless podman: keep the container in the cgroup of the caller, so its limits hold.
if [ "$engine" = podman ]; then set -- --cgroups=disabled; fi
xz -dc "$tarball" | "$engine" run --rm -i "$@" --network=none \
	-v "$here/smoke.sh:/smoke.sh:ro" "$image" sh /smoke.sh -
