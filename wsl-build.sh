#!/bin/bash
set -e
export PATH=/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
cd /root/ollamax
echo "=== CMAKE CONFIGURE ==="
cmake -S . -B build -G Ninja -DCMAKE_BUILD_TYPE=Release -DFETCHCONTENT_SOURCE_DIR_LLAMA_CPP=/root/ollamax/build/_deps/llama_cpp-src
echo "=== CMAKE BUILD ==="
cmake --build build --parallel 8
echo "=== GO BUILD ==="
go build -trimpath -ldflags "-s -w -X=github.com/ollamax/ollamax/version.Version=0.0.0 -X=github.com/ollamax/ollamax/server.mode=release" -o /root/ollamax/ollamax .
echo "=== DONE ==="
ls -lh /root/ollamax/ollamax
