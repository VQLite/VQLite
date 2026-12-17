
# golang
protoc --go_out=. --go_opt=paths=source_relative \
       --go-grpc_out=. --go-grpc_opt=paths=source_relative \
       proto/vqlite.proto

mkdir -p pb
mv proto/vqlite.pb.go pb/
mv proto/vqlite_grpc.pb.go pb/

go mod tidy


# Python
python3 -m grpc_tools.protoc \
       -I./proto \
       --python_out=python_sdk/grpc_client/pb \
       --grpc_python_out=python_sdk/grpc_client/pb \
       ./proto/vqlite.proto

#  pb/vqlite_pb2_grpc.py 文件中查找以 import vqlite_pb2 as vqlite__pb2 开头的行，并将其替换为
#  from . import vqlite_pb2 as vqlite__pb2。前面的 . 表示“从当前包中导入”。

if [[ "$(uname)" == "Darwin" ]]; then
  sed -i '' 's/^import vqlite_pb2 as vqlite__pb2/from . import vqlite_pb2 as vqlite__pb2/' python_sdk/grpc_client/pb/vqlite_pb2_grpc.py
else
  sed -i 's/^import vqlite_pb2 as vqlite__pb2/from . import vqlite_pb2 as vqlite__pb2/' python_sdk/grpc_client/pb/vqlite_pb2_grpc.py
fi
