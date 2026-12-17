import grpc
import random

try:
    from .vqlite_grpc_client import VqliteGrpcClient
except ImportError:  # 兼容直接执行: python3 vqlite_grpc_test.py
    from vqlite_grpc_client import VqliteGrpcClient

# --- 配置 ---
HOST = '100.104.132.61'
PORT = 2627
COLLECTION_NAME = f"my_grpc_test_collection_{random.randint(1000, 9999)}"
DIM = 4  # 向量维度

def main():
    """
    一个完整的 VQLite gRPC 客户端测试流程。
    """
    print(f"Connecting to VQLite gRPC server at {HOST}:{PORT}...")

    # 使用 'with' 语句可以确保在完成后自动关闭连接
    with VqliteGrpcClient(host=HOST, port=PORT) as client:
        try:
            # --- 1. 创建集合 ---
            print(f"\n--- 1. Creating collection: '{COLLECTION_NAME}' with dimension {DIM} ---")
            result = client.create_collection(name=COLLECTION_NAME, dim=DIM)
            print("Response:", result)
            assert result.get('collection_name') == COLLECTION_NAME, "Collection creation failed!"

            # --- 2. 批量添加文档 ---
            print("\n--- 2. Batch adding documents ---")
            docs_to_add = [
                {
                    'vqid': 'doc_A',
                    'metadata': {'type': 'fiction', 'author': 'Alice'},
                    'vectors': [[0.1, 0.2, 0.3, 0.4]],
                    'vectors_tag': [101]
                },
                {
                    'vqid': 'doc_B',
                    'metadata': {'type': 'history', 'author': 'Bob'},
                    'vectors': [[0.9, 0.8, 0.7, 0.6]],
                    'vectors_tag': [102]
                },
                {
                    'vqid': 'doc_C',
                    'metadata': {'type': 'fiction', 'author': 'Charlie'},
                    'vectors': [[0.2, 0.3, 0.4, 0.5]], # 与 doc_A 相似
                    'vectors_tag': [103]
                }
            ]
            result = client.batch_add_documents(COLLECTION_NAME, docs_to_add)
            print("Response:", result)
            assert result.get('status') == 'ok', "Batch add documents failed!"

            result = client.train_collection(COLLECTION_NAME)
            print("Response:", result)
            # --- 3. 获取统计信息 ---
            print("\n--- 3. Getting statistics to verify ---")
            stats = client.statistics()
            print("Response:", stats)
            # 简单的断言来验证
            assert stats.get('collection_count') == '1' or any(
                col.get('collection_name') == COLLECTION_NAME for col in stats.get('collections', [])
            ), "Collection not found in statistics!"

            # --- 4. 执行搜索 ---
            print("\n--- 4. Performing a search ---")
            # 这个查询向量与 doc_A 和 doc_C 很接近
            query_vector = [[0.15, 0.25, 0.35, 0.45]]
            search_results = client.search_collection(COLLECTION_NAME, vectors=query_vector, topk=2)
            print("Search Results:", search_results)
            assert len(search_results.get('data', [])) > 0, "Search returned no results!"
            # data is now a list of lists, so we check the first list (results for first query vector)
            assert len(search_results['data'][0]) > 0, "First query vector returned no results!"
            print(f"Top result VQID: {search_results['data'][0][0]['vqid']}")

            # --- 5. 获取单个文档元数据 ---
            print("\n--- 5. Getting metadata for 'doc_B' ---")
            metadata_result = client.get_document_metadata(COLLECTION_NAME, 'doc_B')
            print("Metadata Result:", metadata_result)
            assert len(metadata_result.get('data', [])) > 0, "Get metadata failed!"
            assert metadata_result['data'][0]['vqid'] == 'doc_B'
            
        except grpc.RpcError as e:
            # 捕获所有 gRPC 相关的错误
            print(f"\n[ERROR] An RPC error occurred: {e.code()} - {e.details()}")
        except AssertionError as e:
            print(f"\n[FAILED] Test assertion failed: {e}")
        except Exception as e:
            print(f"\n[ERROR] An unexpected error occurred: {e}")
        finally:
            # --- 清理 ---
            # 无论成功与否，最后都尝试删除集合，保持环境干净
            print(f"\n--- 6. Cleaning up: Deleting collection '{COLLECTION_NAME}' ---")
            try:
                cleanup_result = client.drop_collection(COLLECTION_NAME)
                print("Cleanup Response:", cleanup_result)
            except grpc.RpcError as e:
                # 如果集合创建失败，删除时可能会报错，这是正常的
                print(f"Cleanup failed (this may be expected if creation failed): {e.details()}")

if __name__ == '__main__':
    main()