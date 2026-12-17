# VQLite - Simple and Lightweight Vector Search Engine based on Google ScaNN

[中文点这里](README_zh-CN.md)

VQLite is a lightweight and simple vector similarity search engine based on Google ScaNN. VQLite provides a simple RESTful API for building vector similarity search services.

The reason we are creating this project is that there is currently no solution that meets our needs (as described in the following paragraph), and we feel that the vector search engines available on the market are too heavy, often requiring a Kubernetes cluster with multiple replicas. This can be a waste of resources and a burden for many projects.

Commonly used vector similarity search engines (such as Milvus, Qdrant, Vearch) are managed by vector dimensions and operate on vectors. In contrast, VQLite processes data based on documents as dimensions. We found that in many cases, there is not a one-to-one relationship between documents and vectors but rather a one-to-many relationship where a document may have multiple vectors. Managing data based solely on vectors can be cumbersome and result in wasted resources when storing multiple metadata copies. Therefore, VQLite's design allows for multiple vectors per document while also allowing storage of metadata without relying on additional storage solutions such as MySQL or Redis.

If you really want to use this project, understand the structure and design of VQLite, or if you want to make some modifications to VQLite to adapt it to your own needs, it is strongly recommended that you read  [Design.md](Design.md).

Of course, the most important aspect is retrieval speed; therefore, we use Google's [ScaNN](https://github.com/google-research/google-research/tree/master/scann) at the core of our system since it may currently be the fastest public vector similarity search method available.
~~In fact, we simply encapsulate ScaNN~~

The following image comes from ScaNN.

![bench](https://github.com/google-research/google-research/raw/master/scann/docs/glove_bench.png)

# Features

- [x] RESTful API
- [x] gRPC API
- [x] Python SDK (HTTP & gRPC)
- [x] Simple and Lightweight
- [x] Fast

# Benchmark


We used 13 million vectors to build the database on AWS machines. Below are the test results.

| Machine     | QPS  | Params(nprobe, reorder, topK) |
|-------------|------|-------------------------------|
| c5.9xlarge  | 7600 | 256,256,30                    |
| c7g.8xlarge | 2900 | 256,256,30                    |
| r5.8xlarge  | 6900 | 256,256,30                    |

# Requirements

- Linux Or MacOS.
- Golang

# Get Started

We provide two ways to use it, compiling from source code and using Docker. We recommend using the Docker.

## Compile from source code

```bash
git clone --recurse-submodules https://github.com/VQLite/VQLite.git
# git submodule update --remote --merge
cd vqindex
bash build.sh vqindex_api
cp bazel-bin/scann/scann_ops/cc/libvqlite_api.so /usr/local/lib/
cp bazel-bin//external/local_config_tf/libtensorflow_framework.* /usr/local/lib/
cd ..
go build cmd/vqlite.go
```

## Docker

First, copy the vqlite.yaml to your machine and make appropriate modifications.
For build options such as `GO_VERSION`, `VQINDEX_CPU_OPT`, and `VQINDEX_HWY_TARGETS`, see [Docker Build](docs/docker.md).

```bash 

docker pull ghcr.io/vqlite/vqlite:latest

docker run --restart=always -d --name vqlite -p 8880:8880 -p 8881:8881 \ 
    -v $(pwd)/vqlite.yaml:/app/vqlite.yaml \
    -v $(pwd)/vqlite_data:/app/vqlite_data \
    vqlite
```

## Example of use

You can check the python_sdk directory for sample code.

Both HTTP and gRPC clients are available under `python_sdk/`.

# Configuration

VQLite is configured via `vqlite.yaml`. Below is a complete example with all available options:

```yaml
serviceConfig:
  host: 0.0.0.0                    # Listen address
  port: 8880                        # HTTP port
  grpcPort: 0                       # gRPC port. 0 or omitted means HTTP port + 1
  runMode: debug                    # "debug" enables debug-level logging; any other value uses info level
  dataPath: ./vqlite_data           # Directory for collection data
  segmentVectorMaxSize: 10000000    # Max vectors per segment before auto-splitting
  segmentLoadConcurrency: 4         # Number of segments to load concurrently on startup
  cgoSearchPoolSize: 0              # Search cgo worker pool size. 0 means runtime.GOMAXPROCS(0)
  cgoDynamicPoolSize: 0             # Add/statistics cgo worker pool size. 0 means runtime.GOMAXPROCS(0)

loggingConfig:
  consoleLoggingEnabled: true       # Print logs to stderr
  encodeLogsAsJson: false           # true = JSON output, false = human-readable colored output
  fileLoggingEnabled: true          # Write logs to a rolling file
  directory: ./logs                 # Log file directory
  filename: vqlite.log              # Log file name
  maxSize: 100                      # Max log file size in MB before rotation
  maxBackups: 3                     # Number of rotated log files to keep
  maxAge: 30                        # Max days to retain old log files
```

### Configuration Notes

- **`segmentLoadConcurrency`**: Controls how many segments are loaded in parallel when a collection is loaded. Higher values speed up startup with many segments but consume more memory. Default: `4`.
- **`cgoSearchPoolSize` / `cgoDynamicPoolSize`**: Bound cgo calls so native search/add/statistics work cannot create unbounded OS threads. Default `0` means `runtime.GOMAXPROCS(0)`.
- **`grpcPort`**: Defaults to `port + 1` when omitted or set to `0`. Set a positive value to bind gRPC to an explicit port.
- **`loggingConfig`**: Missing logging fields use the built-in defaults.
- All config values can be overridden via environment variables with the prefix `VQLITE_`, using underscores for nesting (e.g., `VQLITE_SERVICECONFIG_SEGMENTLOADCONCURRENCY=8`).

# gRPC API

VQLite exposes a gRPC interface on `serviceConfig.grpcPort`, or `serviceConfig.port + 1` when `grpcPort` is omitted or `0`. The proto definition is at `proto/vqlite.proto`.

### Python gRPC SDK

Install dependencies:

```bash
cd python_sdk/grpc_client
pip install -r requirements.txt
```

Quick usage:

```python
from python_sdk.grpc_client.vqlite_grpc_client import VqliteGrpcClient

with VqliteGrpcClient(host='localhost', port=8881) as client:
    # Create a collection
    client.create_collection(name='my_collection', dim=128)

    # Add a document
    client.add_document(
        collection_name='my_collection',
        vqid='doc_1',
        metadata={'title': 'example'},
        vectors=[[0.1] * 128],
    )

    # Train the index
    client.train_collection('my_collection')

    # Search
    results = client.search_collection(
        collection_name='my_collection',
        vectors=[[0.1] * 128],
        topk=10,
    )
    print(results)
```

The SDK includes automatic retry, reconnection, and client-side input validation (vector shape, collection name, query option defaults).

# Tips

- Try to make each segment as large as possible, set it close to the memory limit, and minimize the number of segments. This can improve search speed. The more segments there are, the slower the speed will be.
- According to our tests, the settings of nprobe and topK have little impact on retrieval speed. Reorder has a significant impact on both speed and recall rate. In simple terms, the larger the reorder value, the slower the retrieval speed but with higher recall rate.
- If you have already built the index, you can even delete all datasets.vql files to save disk space.
