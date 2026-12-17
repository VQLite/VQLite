# Docker Build

VQLite uses a multi-stage Docker build:

- `vqindex-builder` builds the native `libvqindex_api` library.
- `go-builder` runs Go tests and builds the VQLite binary.
- `runtime` contains only Debian slim, the VQLite binary, `vqlite.yaml`, and `libvqindex_api`.

## Default Build

```bash
DOCKER_BUILDKIT=1 docker build -t vqlite .
```

The default build uses:

- Go `1.26.3`
- Debian `trixie`
- `VQINDEX_CPU_OPT=native`
- `VQINDEX_HWY_TARGETS=all`

`native` means vqindex is compiled for the CPU of the machine that runs `docker build`. This is the fastest default when the image is built and run on the same class of machines.

## Build Args

### `GO_VERSION`

Overrides the Go image version.

```bash
DOCKER_BUILDKIT=1 docker build \
  --build-arg GO_VERSION=1.26.3 \
  -t vqlite .
```

### `DEBIAN_SUITE`

Overrides the Debian suite used by builder and runtime images.

```bash
DOCKER_BUILDKIT=1 docker build \
  --build-arg DEBIAN_SUITE=trixie \
  -t vqlite .
```

### `VQINDEX_CPU_OPT`

Controls vqindex CPU-specific compiler flags.

- `native`: compile for the current build machine CPU. This is the default and usually fastest.
- `portable`: compile with a conservative baseline for better portability across different machines.

Use `portable` when you build once and run the same image on machines with unknown or older CPU features:

```bash
DOCKER_BUILDKIT=1 docker build \
  --build-arg VQINDEX_CPU_OPT=portable \
  -t vqlite .
```

### `VQINDEX_HWY_TARGETS`

Controls Highway SIMD target generation in vqindex.

- `all`: enable multi-target dispatch. This is the default.
- `static`: build only the selected static target.

```bash
DOCKER_BUILDKIT=1 docker build \
  --build-arg VQINDEX_HWY_TARGETS=all \
  -t vqlite .
```

## China-Friendly Dockerfile

`Dockerfile_CN` keeps the same build behavior, but adds proxy-related build args:

```bash
DOCKER_BUILDKIT=1 docker build \
  -f Dockerfile_CN \
  --build-arg APT_PROXY=http://127.0.0.1:7890 \
  --build-arg GOPROXY=https://goproxy.cn,direct \
  -t vqlite .
```

If no proxy is needed, omit `APT_PROXY`.

## Runtime Config

The runtime image copies `vqlite.yaml` to `/app/vqlite.yaml` and starts with:

```bash
/app/vqlite run
```

Mount your own config and data directory like this:

```bash
docker run --restart=always -d --name vqlite \
  -p 8880:8880 \
  -p 8881:8881 \
  -v "$(pwd)/vqlite.yaml:/app/vqlite.yaml" \
  -v "$(pwd)/vqlite_data:/app/vqlite_data" \
  vqlite
```
