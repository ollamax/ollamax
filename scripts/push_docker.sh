#!/bin/sh

set -eu

export VERSION=${VERSION:-0.0.0}
export GOFLAGS="'-ldflags=-w -s \"-X=github.com/ollamax/ollamax/version.Version=$VERSION\" \"-X=github.com/ollamax/ollamax/server.mode=release\"'"

docker build \
    --push \
    --platform=linux/arm64,linux/amd64 \
    --build-arg=GOFLAGS \
    -f Dockerfile \
    -t ollamax/ollamax -t ollamax/ollamax:$VERSION \
    .
