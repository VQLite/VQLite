import unittest
import threading
from unittest.mock import Mock

from python_sdk.grpc_client.vqlite_grpc_client import VqliteGrpcClient
from python_sdk.grpc_client.pb import vqlite_pb2


class VqliteGrpcClientHelpersTest(unittest.TestCase):
    def test_parse_search_response_flattens_nested_lists(self):
        response = vqlite_pb2.SearchResponse(
            status="ok",
            data=[
                vqlite_pb2.SearchResultList(
                    items=[vqlite_pb2.SearchResultItem(vqid="doc-1", score=0.99, tag=7)]
                ),
                vqlite_pb2.SearchResultList(),
            ],
        )

        parsed = VqliteGrpcClient._parse_search_response(response)

        self.assertEqual("ok", parsed["status"])
        self.assertEqual(2, len(parsed["data"]))
        self.assertEqual("doc-1", parsed["data"][0][0]["vqid"])
        self.assertEqual(7, parsed["data"][0][0]["tag"])
        self.assertEqual([], parsed["data"][1])

    def test_parse_search_response_defaults_empty_data(self):
        response = vqlite_pb2.SearchResponse(status="ok")

        parsed = VqliteGrpcClient._parse_search_response(response)

        self.assertEqual([], parsed["data"])

    def test_validate_vectors_rejects_ragged_shape(self):
        with self.assertRaisesRegex(ValueError, "shape mismatch"):
            VqliteGrpcClient._validate_vectors([[1.0, 2.0], [3.0]])

    def test_validate_vectors_rejects_empty_input(self):
        with self.assertRaisesRegex(ValueError, "non-empty list"):
            VqliteGrpcClient._validate_vectors([])

    def test_normalize_query_options_applies_defaults(self):
        options = VqliteGrpcClient._normalize_query_options(0, -1, None, 0)

        self.assertEqual(30, options.top_k)
        self.assertEqual(128, options.n_probe)
        self.assertEqual(128, options.reorder)
        self.assertEqual(60, options.timeout)
        self.assertFalse(options.HasField("rerank"))

        opt_off = VqliteGrpcClient._normalize_query_options(10, 32, 64, 30, rerank=0)
        self.assertTrue(opt_off.HasField("rerank"))
        self.assertEqual(0, opt_off.rerank)

        opt_single = VqliteGrpcClient._normalize_query_options(10, 32, 64, 30, rerank=1)
        self.assertTrue(opt_single.HasField("rerank"))
        self.assertEqual(1, opt_single.rerank)

        opt_full = VqliteGrpcClient._normalize_query_options(10, 32, 64, 30, rerank=2)
        self.assertTrue(opt_full.HasField("rerank"))
        self.assertEqual(2, opt_full.rerank)

    def test_to_dict_converts_proto_int64_strings_to_http_numbers(self):
        response = vqlite_pb2.CountResponse(status="ok", count=3)

        parsed = VqliteGrpcClient._to_dict(response)

        self.assertEqual({"status": "ok", "count": 3}, parsed)

    def test_to_dict_keeps_vqlite_statistics_http_shape(self):
        response = vqlite_pb2.VQLiteStatisticsResponse(
            status="ok",
            data=vqlite_pb2.VQLiteStatistics(
                collection_count=1,
                total_index_size=2,
                total_doc_count=3,
            ),
        )

        parsed = VqliteGrpcClient._to_dict(response)

        self.assertEqual("ok", parsed["status"])
        self.assertEqual(1, parsed["data"]["collection_count"])
        self.assertEqual(2, parsed["data"]["total_index_size"])
        self.assertEqual(3, parsed["data"]["total_doc_count"])
        self.assertNotIn("doc_count", parsed["data"])

    def test_to_dict_keeps_create_collection_http_shape(self):
        response = vqlite_pb2.CollectionStatisticsResponse(
            status="ok",
            data=vqlite_pb2.CollectionStatistics(collection_name="songs"),
        )

        parsed = VqliteGrpcClient._to_dict(response)

        self.assertEqual({"status": "ok", "data": {"collection_name": "songs"}}, parsed)

    def test_metadata_normalization_does_not_coerce_user_metadata_numbers(self):
        payload = {
            "status": "ok",
            "data": [
                {
                    "vqid": "doc-1",
                    "segment_id": "4",
                    "data": {"segment_id": "user-visible-string"},
                }
            ],
        }

        parsed = VqliteGrpcClient._normalize_http_scalars(payload)

        self.assertEqual(4, parsed["data"][0]["segment_id"])
        self.assertEqual("user-visible-string", parsed["data"][0]["data"]["segment_id"])

    def test_ensure_connected_skips_reconnect_when_channel_has_no_get_state(self):
        client = VqliteGrpcClient.__new__(VqliteGrpcClient)
        client._channel = object()
        client._lock = threading.RLock()
        client._connect = Mock()

        client._ensure_connected()

        client._connect.assert_not_called()

    def test_ensure_connected_connects_when_channel_is_missing(self):
        client = VqliteGrpcClient.__new__(VqliteGrpcClient)
        client._channel = None
        client._lock = threading.RLock()
        client._connect = Mock()

        client._ensure_connected()

        client._connect.assert_called_once_with()


if __name__ == "__main__":
    unittest.main()
