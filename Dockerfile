# syntax=docker/dockerfile:1.7

ARG GO_VERSION=1.26.3
ARG DEBIAN_SUITE=trixie
ARG VQINDEX_CPU_OPT=native
ARG VQINDEX_HWY_TARGETS=all

FROM golang:${GO_VERSION}-${DEBIAN_SUITE} AS vqindex-builder

SHELL ["/bin/bash", "-o", "pipefail", "-c"]

ARG VQINDEX_CPU_OPT
ARG VQINDEX_HWY_TARGETS

RUN apt-get update && \
    apt-get install -y --no-install-recommends \
        ca-certificates \
        clang \
        curl \
        lld \
        python3 \
        python3-dev && \
    rm -rf /var/lib/apt/lists/*

WORKDIR /src/vqlite/vqindex
COPY vqindex/ ./

ENV TEST_TMPDIR=/root/.cache/bazel \
    VQINDEX_CPU_OPT=${VQINDEX_CPU_OPT} \
    VQINDEX_HWY_TARGETS=${VQINDEX_HWY_TARGETS}

RUN --mount=type=cache,target=/root/.cache/bazel \
    --mount=type=cache,target=/src/vqlite/vqindex/.tools \
    ./build.sh vqindex_api && \
    test -f libs/libvqindex_api.so && \
    ls -lh libs/

FROM golang:${GO_VERSION}-${DEBIAN_SUITE} AS go-builder

SHELL ["/bin/bash", "-o", "pipefail", "-c"]

RUN apt-get update && \
    apt-get install -y --no-install-recommends \
        ca-certificates \
        clang \
        lld && \
    rm -rf /var/lib/apt/lists/*

WORKDIR /src/vqlite

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . ./
COPY --from=vqindex-builder /src/vqlite/vqindex/libs/ ./vqindex/libs/

RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg/mod \
    go test ./...

RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg/mod \
    CGO_ENABLED=1 go build -ldflags="-s -w" -o /go/bin/vqlite ./cmd

FROM debian:${DEBIAN_SUITE}-slim AS runtime

RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates && \
    rm -rf /var/lib/apt/lists/*

WORKDIR /app

COPY --from=vqindex-builder /src/vqlite/vqindex/libs/libvqindex_api.so /usr/local/lib/libvqindex_api.so
RUN ldconfig

COPY --from=go-builder /go/bin/vqlite /app/vqlite
COPY vqlite.yaml /app/vqlite.yaml

ENV LD_LIBRARY_PATH=/usr/local/lib

EXPOSE 8880 8881
ENTRYPOINT ["/app/vqlite"]
CMD ["run"]
