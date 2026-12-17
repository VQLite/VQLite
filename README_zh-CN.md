# VQLite - Simple and Lightweight Vector Search Engine based on Google ScaNN

VQLite 是一个基于 Google ScaNN 的轻量简单的向量搜索引擎。VQLite 提供了一套简单的 RESTful API 用来构建向量搜索服务。

我们写这个项目的原因是目前没有适配我们需求的（可以见下面一段），而且我们觉得目前市面上的向量检索引擎都太重了，动不动就上个 Kubernetes 集群，加上多个副本, 对于很多项目来说实际上是资源的浪费和运维的负担。

目前常见的向量检索引擎（比如 Milvus, Qdrant, Vearch），都是以 vector 维度来管理的，操作的对象都是 vector。与之不同的是，VQLite
在处理数据上是按照 document 为维度处理的。因为在我们的使用中发现很多时候 document 和 vector 不是一对一的关系而是一对多，
也就是说一个 document 可能会有很多的向量，如果按照 vector 来管理数据的话就会很麻烦，而且在存储多份 metadata 上也会造成资源的浪费。所以
VQLite 的设计是一个 document 可以有很多的 vector，同时 document 还可以存储 metadata，基础信息都可以存进来不需要借助另外的存储（mysql
redis 之类的）。

如果你真的想用这个项目，想了解 VQLite 的结构和设计，或者你想对 VQLite 做一些修改来适配你自己的需求，强烈建议你阅读一下 [Design_zh-CN.md](Design_zh-CN.md)。

当然，最重要的是检索速度，所以我们的底层用了 Google
的 [ScaNN](https://github.com/google-research/google-research/tree/master/scann)，因为它截止到目前为止可能是公开的**最快的**检索引擎。~~其实我们就是对 ScaNN 的一个的封装~~

下图来自 ScaNN

![bench](https://github.com/google-research/google-research/raw/master/scann/docs/glove_bench.png)

# Features

- [x] RESTful API
- [x] gRPC API
- [x] Python SDK（HTTP & gRPC）
- [x] Simple and Lightweight
- [x] Fast

# Benchmark

我们使用 1300 万的向量在 AWS 的机器上建库，下面是测试的结果

| Machine     | QPS  | Params(nprobe, reorder, topK) |
|-------------|------|-------------------------------|
| c5.9xlarge  | 7600 | 256,256,30                    |
| c7g.8xlarge | 2900 | 256,256,30                    |
| r5.8xlarge  | 6900 | 256,256,30                    |

# Requirements

- Linux Or MacOS.
- Golang

# Get Started

我们提供两种使用方式从源码编译和 Docker，我们建议使用 Docker 方式。

## 从源码编译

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
首先复制一下 vqlite.yaml 到你的机器上并做合适的修改
构建参数（例如 `GO_VERSION`、`VQINDEX_CPU_OPT`、`VQINDEX_HWY_TARGETS`）见 [Docker Build](docs/docker.md)。
```bash 
docker pull ghcr.io/vqlite/vqlite:latest
docker run --restart=always -d --name vqlite -p 8880:8880 -p 8881:8881 \ 
    -v $(pwd)/vqlite.yaml:/app/vqlite.yaml \
    -v $(pwd)/vqlite_data:/app/vqlite_data \
    vqlite
```

## 调用示例

可以查看 python_sdk 目录，有示例代码。支持 HTTP 和 gRPC 两种客户端。

# 配置说明

VQLite 通过 `vqlite.yaml` 进行配置。以下是包含所有可用选项的完整示例：

```yaml
serviceConfig:
  host: 0.0.0.0                    # 监听地址
  port: 8880                        # HTTP 端口
  grpcPort: 0                       # gRPC 端口。0 或省略表示 HTTP 端口 + 1
  runMode: debug                    # "debug" 开启 debug 级别日志，其他值使用 info 级别
  dataPath: ./vqlite_data           # 集合数据存储目录
  segmentVectorMaxSize: 10000000    # 每个 segment 的最大向量数，超出后自动分裂
  segmentLoadConcurrency: 4         # 启动时并行加载 segment 的数量
  cgoSearchPoolSize: 0              # search cgo worker pool 大小。0 表示 runtime.GOMAXPROCS(0)
  cgoDynamicPoolSize: 0             # add/statistics cgo worker pool 大小。0 表示 runtime.GOMAXPROCS(0)

loggingConfig:
  consoleLoggingEnabled: true       # 是否将日志输出到 stderr
  encodeLogsAsJson: false           # true = JSON 格式输出，false = 人类可读的彩色输出
  fileLoggingEnabled: true          # 是否写入滚动日志文件
  directory: ./logs                 # 日志文件目录
  filename: vqlite.log              # 日志文件名
  maxSize: 100                      # 日志文件最大体积（MB），超出后自动轮转
  maxBackups: 3                     # 保留的旧日志文件数量
  maxAge: 30                        # 旧日志文件最大保留天数
```

### 配置注意事项

- **`segmentLoadConcurrency`**：控制加载集合时并行加载 segment 的数量。值越大，多 segment 场景下启动越快，但内存消耗越大。默认值：`4`。
- **`cgoSearchPoolSize` / `cgoDynamicPoolSize`**：限制 cgo search/add/statistics 的并发，避免 native 调用导致 OS thread 无界增长。默认 `0` 表示 `runtime.GOMAXPROCS(0)`。
- **`grpcPort`**：省略或设置为 `0` 时默认使用 `port + 1`。设置为正数时，gRPC 会监听这个显式端口。
- **`loggingConfig`**：缺失的日志字段会使用内置默认值。
- 所有配置项都可以通过环境变量覆盖，前缀为 `VQLITE_`，用下划线表示层级（例如 `VQLITE_SERVICECONFIG_SEGMENTLOADCONCURRENCY=8`）。

# gRPC 接口

VQLite 在 `serviceConfig.grpcPort` 端口暴露 gRPC 接口；如果 `grpcPort` 省略或为 `0`，则默认使用 `serviceConfig.port + 1`。Proto 定义文件位于 `proto/vqlite.proto`。

### Python gRPC SDK

安装依赖：

```bash
cd python_sdk/grpc_client
pip install -r requirements.txt
```

快速使用：

```python
from python_sdk.grpc_client.vqlite_grpc_client import VqliteGrpcClient

with VqliteGrpcClient(host='localhost', port=8881) as client:
    # 创建集合
    client.create_collection(name='my_collection', dim=128)

    # 添加文档
    client.add_document(
        collection_name='my_collection',
        vqid='doc_1',
        metadata={'title': 'example'},
        vectors=[[0.1] * 128],
    )

    # 训练索引
    client.train_collection('my_collection')

    # 搜索
    results = client.search_collection(
        collection_name='my_collection',
        vectors=[[0.1] * 128],
        topk=10,
    )
    print(results)
```

SDK 内置了自动重试、自动重连以及客户端侧的输入校验（向量形状、集合名、查询参数默认值）。

# Tips

- 尽量让一个 Segment 尽可能的大，贴着内存的上限设置，尽量减少 Segment 的数量，这样可以提高检索速度。Segment 的数量越多，速度就会越慢。
- 根据我们的测试，nprobe 和 topK 的设置对检索速度影响不大。reorder对速度和召回影响很大，简单来说就是 reorder 越大，检索速度越慢，召回率越高。
- 如果你已经建好索引了，你甚至可以把所有的 datasets.vql 文件都删掉，来节约磁盘。
