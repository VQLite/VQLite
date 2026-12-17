import logging
import grpc
import threading
from functools import wraps
from typing import List, Dict, Any, Optional

from tenacity import (
    retry,
    stop_after_attempt,
    wait_exponential,
    retry_if_exception_type,
    before_sleep_log
)

# 导入从 .proto 文件生成的代码
try:
    from .pb import vqlite_pb2
    from .pb import vqlite_pb2_grpc
except ImportError:  # 兼容直接执行同级脚本: python3 vqlite_grpc_test.py
    from pb import vqlite_pb2
    from pb import vqlite_pb2_grpc

# 导入用于处理 Protobuf 和 JSON 之间转换的工具
from google.protobuf.json_format import MessageToDict
from google.protobuf.struct_pb2 import Struct

logger = logging.getLogger(__name__)

# 可重试的 gRPC 状态码
RETRYABLE_GRPC_CODES = {
    grpc.StatusCode.UNAVAILABLE,  # 服务不可用（网络断开等）
    grpc.StatusCode.DEADLINE_EXCEEDED,  # 超时
    grpc.StatusCode.ABORTED,  # 请求被中止
    grpc.StatusCode.RESOURCE_EXHAUSTED,  # 资源耗尽（可能是暂时的）
}


class GrpcRetryableError(Exception):
    """可重试的 gRPC 错误包装类"""

    def __init__(self, message: str, original_error: Optional[grpc.RpcError] = None):
        super().__init__(message)
        self.original_error = original_error


def _is_retryable_grpc_error(error: grpc.RpcError) -> bool:
    """检查 gRPC 错误是否可重试"""
    if hasattr(error, 'code'):
        return error.code() in RETRYABLE_GRPC_CODES
    return False


def _wrap_grpc_error(func):
    """装饰器：将可重试的 gRPC 错误包装为 GrpcRetryableError"""

    @wraps(func)
    def wrapper(*args, **kwargs):
        try:
            return func(*args, **kwargs)
        except grpc.RpcError as e:
            if _is_retryable_grpc_error(e):
                # 只有在 debug 级别才打印详细堆栈，避免日志刷屏，warning 级别打印简要信息
                logger.warning(f"gRPC retryable error in {func.__name__}: {e.code()} - {e.details()}")
                raise GrpcRetryableError(f"{e.code()}: {e.details()}", e) from e
            else:
                # 非重试错误，直接抛出
                logger.error(f"gRPC non-retryable error in {func.__name__}: {e.code()} - {e.details()}")
                raise

    return wrapper


class VqliteGrpcClient:
    """
    VQLite gRPC Python SDK

    内置重试机制和自动重连功能，适用于生产环境。

    Attributes:
        host: gRPC 服务器地址
        port: gRPC 服务器端口
    """

    # gRPC channel 选项，优化连接稳定性
    CHANNEL_OPTIONS = [
        ('grpc.keepalive_time_ms', 30000),  # 30秒发送一次 keepalive ping
        ('grpc.keepalive_timeout_ms', 10000),  # 10秒等待 keepalive 响应
        ('grpc.keepalive_permit_without_calls', 1),  # 允许在没有调用时发送 keepalive
        ('grpc.http2.max_pings_without_data', 0),  # 无限制 ping
        ('grpc.http2.min_time_between_pings_ms', 10000),  # ping 间隔最小10秒
        ('grpc.enable_retries', 1),  # 启用内置重试
        ('grpc.initial_reconnect_backoff_ms', 1000),  # 初始重连等待1秒
        ('grpc.max_reconnect_backoff_ms', 30000),  # 最大重连等待30秒
    ]

    # Protobuf JSON encodes int64/uint64 as strings. The HTTP API returns these
    # fields as JSON numbers, so normalize only VQLite-owned scalar fields and
    # leave user metadata untouched.
    _INTEGER_FIELDS = {
        "count",
        "dataset_size",
        "vid_size",
        "index_size",
        "nlist",
        "vec_dim",
        "brute_threshold",
        "trained_at",
        "segment_id",
        "dim",
        "vector_count",
        "doc_count",
        "total_doc_count",
        "segment_count",
        "total_index_size",
        "collection_count",
        "tag",
    }

    def __init__(self, host: str = 'localhost', port: int = 8881):
        """
        初始化 gRPC 客户端

        Args:
            host: gRPC 服务器地址
            port: gRPC 服务器端口
        """
        self.host = host
        self.port = port
        self._address = f"{host}:{port}"
        self._channel: Optional[grpc.Channel] = None
        self._stub: Optional[vqlite_pb2_grpc.VQLiteServiceStub] = None
        self._lock = threading.RLock()  # 线程锁，防止并发重连
        self._connect()
        logger.info(f"VQLite gRPC client initialized for {self._address}")

    def _connect(self):
        """创建/重建 gRPC 连接"""
        with self._lock:
            if self._channel is not None:
                try:
                    self._channel.close()
                except Exception:
                    pass

            self._channel = grpc.insecure_channel(
                self._address,
                options=self.CHANNEL_OPTIONS
            )
            self._stub = vqlite_pb2_grpc.VQLiteServiceStub(self._channel)
            logger.debug(f"gRPC channel connected to {self._address}")

    def _ensure_connected(self):
        """确保连接可用，必要时重连"""
        if self._channel is None:
            with self._lock:
                if self._channel is None:
                    self._connect()
            return

        get_state = getattr(self._channel, 'get_state', None)
        if not callable(get_state):
            # 某些 grpcio 版本/实现没有公开 get_state，保留现有 channel，
            # 由 gRPC 自身重连机制和 RPC 级别重试处理瞬时故障。
            return

        # 快速检查，不加锁
        try:
            # 使用 get_state 替代直接访问私有成员，try_to_connect=True 会尝试建立连接
            state = get_state(try_to_connect=True)
            if state != grpc.ChannelConnectivity.SHUTDOWN:
                return
        except Exception:
            # 如果状态检查失败，谨慎地尝试重连
            pass

        # 需要重连或初始化，加锁处理
        with self._lock:
            if self._channel is None:
                self._connect()
                return

            get_state = getattr(self._channel, 'get_state', None)
            if not callable(get_state):
                return

            try:
                state = get_state(try_to_connect=True)
                if state == grpc.ChannelConnectivity.SHUTDOWN:
                    logger.warning("gRPC channel is shutdown, reconnecting...")
                    self._connect()
            except Exception as e:
                logger.warning(f"Channel state check failed: {e}, reconnecting...")
                self._connect()

    def reconnect(self):
        """手动强制重连"""
        logger.info("Forcing gRPC reconnection...")
        self._connect()

    def close(self):
        """关闭 gRPC channel"""
        if self._channel is not None:
            try:
                self._channel.close()
            except Exception:
                pass
            self._channel = None
            self._stub = None
            logger.debug("gRPC channel closed")

    def __enter__(self):
        return self

    def __exit__(self, exc_type, exc_val, exc_tb):
        self.close()

    @staticmethod
    def _to_dict(response_message) -> Dict:
        """将 gRPC 响应消息转换为字典"""
        return VqliteGrpcClient._normalize_http_scalars(
            MessageToDict(response_message, preserving_proto_field_name=True)
        )

    @staticmethod
    def _normalize_http_scalars(value, parent_key: Optional[str] = None):
        if parent_key == "metadata":
            return value

        if isinstance(value, list):
            return [VqliteGrpcClient._normalize_http_scalars(item, parent_key) for item in value]

        if isinstance(value, dict):
            normalized = {}
            is_document_metadata_result = "vqid" in value and "segment_id" in value and "data" in value

            for key, item in value.items():
                if key == "data" and is_document_metadata_result:
                    normalized[key] = item
                else:
                    normalized[key] = VqliteGrpcClient._normalize_http_scalars(item, key)

            return normalized

        if parent_key in VqliteGrpcClient._INTEGER_FIELDS and isinstance(value, str):
            if value.isdigit() or (value.startswith("-") and value[1:].isdigit()):
                return int(value)

        return value

    @staticmethod
    def _normalize_query_options(
            topk: int,
            nprobe: int,
            reorder: int,
            timeout: int,
            rerank: Optional[int] = None
    ) -> vqlite_pb2.QueryOptions:
        kwargs = {
            "top_k": topk if topk and topk > 0 else 30,
            "n_probe": nprobe if nprobe and nprobe > 0 else 128,
            "reorder": reorder if reorder and reorder > 0 else 128,
            "timeout": timeout if timeout and timeout > 0 else 60,
        }
        if rerank is not None:
            kwargs["rerank"] = int(rerank)
        return vqlite_pb2.QueryOptions(**kwargs)

    @staticmethod
    def _metadata_to_struct(metadata: Optional[Dict[str, Any]]) -> Struct:
        metadata_struct = Struct()
        if metadata:
            metadata_struct.update(metadata)
        return metadata_struct

    @staticmethod
    def _validate_vectors(vectors):
        if not hasattr(vectors, '__len__') or len(vectors) == 0:
            raise ValueError("vectors must be a non-empty list of vectors")

        expected_dim = None
        for index, vector in enumerate(vectors):
            if not hasattr(vector, '__len__') or len(vector) == 0:
                raise ValueError(f"vectors[{index}] must be a non-empty list")
            if expected_dim is None:
                expected_dim = len(vector)
            elif len(vector) != expected_dim:
                raise ValueError(
                    f"vectors shape mismatch: vectors[{index}] has dim {len(vector)}, expected {expected_dim}"
                )

    @staticmethod
    def _validate_collection_name(collection_name: str):
        if not isinstance(collection_name, str) or not collection_name.strip():
            raise ValueError("collection_name must be a non-empty string")

    @staticmethod
    def _validate_collection_names(collection_names: List[str]):
        if not isinstance(collection_names, list) or len(collection_names) == 0:
            raise ValueError("collection_names must be a non-empty list")
        for index, collection_name in enumerate(collection_names):
            if not isinstance(collection_name, str) or not collection_name.strip():
                raise ValueError(f"collection_names[{index}] must be a non-empty string")

    @staticmethod
    def _parse_search_response(response_message) -> Dict:
        """
        解析搜索响应，将嵌套的 SearchResultList 结构扁平化为二维列表

        返回格式:
        {
            "status": "ok",
            "data": [
                [  # 第一个查询向量的结果
                    {"vqid": "...", "score": 0.9, "metadata": {...}, "tag": 0},
                    ...
                ],
                [  # 第二个查询向量的结果
                    ...
                ],
            ]
        }
        """
        result = VqliteGrpcClient._to_dict(response_message)

        # 将 data 中的 SearchResultList 扁平化: [{'items': [...]}, ...] -> [[...], ...]
        if "data" in result and isinstance(result["data"], list):
            flattened_data = []
            for result_list in result["data"]:
                # 每个 result_list 是一个 SearchResultList，包含 "items" 字段
                if isinstance(result_list, dict) and "items" in result_list:
                    flattened_data.append(result_list["items"])
                else:
                    # 如果 items 为空或不存在，添加空列表
                    flattened_data.append([])
            result["data"] = flattened_data
        else:
            result["data"] = []

        return result

    # --- 搜索方法（带重试） ---

    @retry(
        retry=retry_if_exception_type(GrpcRetryableError),
        stop=stop_after_attempt(3),
        wait=wait_exponential(multiplier=1, min=4, max=10),
        before_sleep=before_sleep_log(logger, logging.WARNING),
        reraise=True
    )
    @_wrap_grpc_error
    def search_collection(
            self,
            collection_name: str,
            vectors: List[List[float]],
            topk: int = 30,
            nprobe: int = 128,
            reorder: int = 128,
            timeout: int = 60,
            rerank: Optional[int] = None
    ) -> Dict:
        """
        在单个集合中搜索向量

        Args:
            collection_name: 集合名称
            vectors: 查询向量列表
            topk: 返回最相似的 K 个结果
            nprobe: IVF 搜索参数
            reorder: 重排序参数
            timeout: 超时时间（秒）
            rerank: 重排模式（0: 关闭重排, 1: 单段重排, 2: 全重排/含跨段, None: 默认全重排）

        Returns:
            搜索结果字典
        """
        self._ensure_connected()
        self._validate_collection_name(collection_name)
        self._validate_vectors(vectors)

        opts = self._normalize_query_options(topk, nprobe, reorder, timeout, rerank)
        pb_vectors = [vqlite_pb2.Vector(values=vec) for vec in vectors]

        request = vqlite_pb2.SearchRequest(
            collection_name=collection_name,
            vectors=pb_vectors,
            opt=opts
        )

        logger.info(f"search collection (grpc) opt: {self._to_dict(opts)}, collection: {collection_name}")
        response = self._stub.Search(request, timeout=opts.timeout)
        return self._parse_search_response(response)

    @retry(
        retry=retry_if_exception_type(GrpcRetryableError),
        stop=stop_after_attempt(3),
        wait=wait_exponential(multiplier=1, min=4, max=10),
        before_sleep=before_sleep_log(logger, logging.WARNING),
        reraise=True
    )
    @_wrap_grpc_error
    def search_collections(
            self,
            collection_names: List[str],
            vectors: List[List[float]],
            topk: int = 30,
            nprobe: int = 128,
            reorder: int = 128,
            timeout: int = 60,
            rerank: Optional[int] = None
    ) -> Dict:
        """
        在多个集合中搜索向量

        Args:
            collection_names: 集合名称列表
            vectors: 查询向量列表
            topk: 返回最相似的 K 个结果
            nprobe: IVF 搜索参数
            reorder: 重排序参数
            timeout: 超时时间（秒）
            rerank: 重排模式（0: 关闭重排, 1: 单段重排, 2: 全重排/含跨段, None: 默认全重排）

        Returns:
            搜索结果字典
        """
        self._ensure_connected()
        self._validate_collection_names(collection_names)
        self._validate_vectors(vectors)

        opts = self._normalize_query_options(topk, nprobe, reorder, timeout, rerank)
        pb_vectors = [vqlite_pb2.Vector(values=vec) for vec in vectors]

        request = vqlite_pb2.SearchMultipleCollectionsRequest(
            collection_names=collection_names,
            vectors=pb_vectors,
            opt=opts
        )

        logger.info(f"search collections (grpc) opt: {self._to_dict(opts)}, collections: {collection_names}")
        response = self._stub.SearchMultipleCollections(request, timeout=opts.timeout)
        return self._parse_search_response(response)

    # --- 系统接口 ---

    @retry(
        retry=retry_if_exception_type(GrpcRetryableError),
        stop=stop_after_attempt(3),
        wait=wait_exponential(multiplier=1, min=2, max=10),
        reraise=True
    )
    @_wrap_grpc_error
    def statistics(self) -> Dict:
        """获取 VQLite 的统计信息"""
        self._ensure_connected()
        response = self._stub.GetStatistics(vqlite_pb2.google_dot_protobuf_dot_empty__pb2.Empty())
        return self._to_dict(response)

    def stat(self) -> Dict:
        """statistics 的别名"""
        return self.statistics()

    # --- 集合管理 ---

    @_wrap_grpc_error
    def create_collection(self, name: str, dim: int) -> Dict:
        """创建一个新的集合"""
        self._ensure_connected()
        request = vqlite_pb2.CreateCollectionRequest(name=name, dim=dim)
        response = self._stub.CreateCollection(request)
        return self._to_dict(response)

    @_wrap_grpc_error
    def drop_collection(self, collection_name: str) -> Dict:
        """删除一个集合"""
        self._ensure_connected()
        request = vqlite_pb2.DropCollectionRequest(collection_name=collection_name)
        response = self._stub.DropCollection(request)
        return self._to_dict(response)

    @_wrap_grpc_error
    def train_collection(self, collection_name: str, threads: int = 0, ignore_check: bool = False) -> Dict:
        """训练一个集合"""
        self._ensure_connected()
        request = vqlite_pb2.TrainCollectionRequest(
            collection_name=collection_name,
            threads=threads,
            ignore_check=ignore_check
        )
        response = self._stub.TrainCollection(request)
        return self._to_dict(response)

    @_wrap_grpc_error
    def load_collection(self, collection_name: str) -> Dict:
        """加载一个集合到内存"""
        self._ensure_connected()
        request = vqlite_pb2.LoadCollectionRequest(collection_name=collection_name)
        response = self._stub.LoadCollection(request)
        return self._to_dict(response)

    @_wrap_grpc_error
    def dump_collection(self, collection_name: str) -> Dict:
        """持久化整个集合"""
        self._ensure_connected()
        request = vqlite_pb2.DumpCollectionRequest(collection_name=collection_name)
        response = self._stub.DumpCollection(request)
        return self._to_dict(response)

    @_wrap_grpc_error
    def dump_collection_index(self, collection_name: str) -> Dict:
        """持久化集合索引"""
        self._ensure_connected()
        request = vqlite_pb2.DumpCollectionIndexRequest(collection_name=collection_name)
        response = self._stub.DumpCollectionIndex(request)
        return self._to_dict(response)

    @_wrap_grpc_error
    def dump_collection_metadata(self, collection_name: str) -> Dict:
        """持久化集合元数据"""
        self._ensure_connected()
        request = vqlite_pb2.DumpCollectionMetadataRequest(collection_name=collection_name)
        response = self._stub.DumpCollectionMetadata(request)
        return self._to_dict(response)

    @_wrap_grpc_error
    def detach_collection(self, collection_name: str) -> Dict:
        """从内存中卸载集合"""
        self._ensure_connected()
        request = vqlite_pb2.DetachCollectionRequest(collection_name=collection_name)
        response = self._stub.DetachCollection(request)
        return self._to_dict(response)

    @_wrap_grpc_error
    def update_segment_vector_max_size(self, segment_vector_max_size: int) -> Dict:
        """更新 segmentVectorMaxSize 配置"""
        self._ensure_connected()
        request = vqlite_pb2.UpdateConfigRequest(segment_vector_max_size=segment_vector_max_size)
        response = self._stub.UpdateConfig(request)
        return self._to_dict(response)

    # --- 文档管理 ---

    @_wrap_grpc_error
    def add_document(
            self,
            collection_name: str,
            vqid: str,
            metadata: Dict[str, Any],
            vectors: List[List[float]],
            vectors_tag: List[int] = None
    ) -> Dict:
        """向集合中添加单个文档"""
        self._ensure_connected()
        if vectors_tag is None:
            vectors_tag = []

        pb_vectors = [vqlite_pb2.Vector(values=vec) for vec in vectors]

        doc = vqlite_pb2.Document(
            vqid=vqid,
            metadata=self._metadata_to_struct(metadata),
            vectors=pb_vectors,
            vectors_tag=vectors_tag
        )

        request = vqlite_pb2.AddDocumentRequest(
            collection_name=collection_name,
            document=doc
        )
        response = self._stub.AddDocument(request)
        return self._to_dict(response)

    @_wrap_grpc_error
    def batch_add_documents(self, collection_name: str, documents: List[Dict]) -> Dict:
        """
        批量添加文档

        Args:
            collection_name: 集合名称
            documents: 文档列表，每个文档是一个字典
        """
        self._ensure_connected()
        pb_docs = []
        for doc_dict in documents:
            pb_vectors = [vqlite_pb2.Vector(values=vec) for vec in doc_dict.get("vectors", [])]

            pb_docs.append(vqlite_pb2.Document(
                vqid=doc_dict.get("vqid", ""),
                metadata=self._metadata_to_struct(doc_dict.get("metadata")),
                vectors=pb_vectors,
                vectors_tag=doc_dict.get("vectors_tag", [])
            ))

        request = vqlite_pb2.BatchAddDocumentsRequest(
            collection_name=collection_name,
            documents=pb_docs
        )
        response = self._stub.BatchAddDocuments(request)
        return self._to_dict(response)

    @_wrap_grpc_error
    def delete_document(self, collection_name: str, vqid: str) -> Dict:
        """根据 vqid 删除文档"""
        self._ensure_connected()
        request = vqlite_pb2.DeleteDocumentRequest(collection_name=collection_name, vqid=vqid)
        response = self._stub.DeleteDocument(request)
        return self._to_dict(response)

    @_wrap_grpc_error
    def update_document_metadata(self, collection_name: str, vqid: str, metadata: Dict[str, Any]) -> Dict:
        """更新文档的元数据"""
        self._ensure_connected()
        request = vqlite_pb2.UpdateDocumentMetadataRequest(
            collection_name=collection_name,
            vqid=vqid,
            metadata=self._metadata_to_struct(metadata)
        )
        response = self._stub.UpdateDocumentMetadata(request)
        return self._to_dict(response)

    def update_document(self, collection_name: str, vqid: str, metadata: Dict[str, Any]) -> Dict:
        """update_document_metadata 的 HTTP SDK 兼容别名"""
        return self.update_document_metadata(collection_name, vqid, metadata)

    @_wrap_grpc_error
    def get_document_metadata(self, collection_name: str, vqid: str, all_duplicates: bool = False) -> Dict:
        """获取文档的元数据"""
        self._ensure_connected()
        request = vqlite_pb2.GetDocumentMetadataRequest(
            collection_name=collection_name,
            vqid=vqid,
            all=all_duplicates
        )
        response = self._stub.GetDocumentMetadata(request)
        return self._to_dict(response)


# --- 使用示例 ---
if __name__ == '__main__':
    import random

    logging.basicConfig(level=logging.DEBUG)

    HOST = 'localhost'
    PORT = 8881

    with VqliteGrpcClient(host=HOST, port=PORT) as client:
        # 测试搜索
        try:
            result = client.search_collection(
                'cover_song_global',
                vectors=[[random.random() for _ in range(128)]],
                topk=6,
                nprobe=256,
                reorder=128
            )
            print("Search result:", result)
        except Exception as e:
            print(f"Error: {e}")
