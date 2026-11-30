package websocket_router

import (
	"encoding/json"
	"testing"

	"github.com/haierkeys/fast-note-sync-service/internal/dto"
	v1 "github.com/haierkeys/fast-note-sync-service/internal/proto/v1"
	"github.com/haierkeys/fast-note-sync-service/pkg/code"
	"github.com/stretchr/testify/assert"
	"google.golang.org/protobuf/proto"
)

// TestFileDeleteNotFoundAck_Contract pins the idempotent ack the FileDelete handler sends for a
// path the server never stored: success envelope, the caller's path/pathHash echoed back, the
// vault/context preserved for client-side routing, and lastTime exactly 0 so the client does not
// advance its sync watermark for a no-op delete (receiveFileDeleteAck guards on a non-zero lastTime).
// TestFileDeleteNotFoundAck_Contract 钉住 FileDelete handler 为服务端从未存储的路径发送的幂等 Ack：
// 成功信封、原样回显调用方的 path/pathHash、保留 vault/context 供客户端路由、lastTime 严格为 0，
// 使客户端不会为一次空操作删除推进同步水位线（receiveFileDeleteAck 只对非零 lastTime 推进）。
func TestFileDeleteNotFoundAck_Contract(t *testing.T) {
	params := &dto.FileDeleteRequest{
		Vault:    "MyVault",
		Path:     "bz-reader/storage/bz-reader.json.tmp",
		PathHash: "123456",
		Context:  "ctx-9",
	}

	got := fileDeleteNotFoundAck(params)

	assert.Equal(t, code.Success.Code(), got.Code())
	assert.Equal(t, "MyVault", got.Vault())
	assert.Equal(t, "ctx-9", got.Context())

	msg, ok := got.Data().(dto.FileDeleteAckMessage)
	if !assert.True(t, ok, "Data must be dto.FileDeleteAckMessage by value, got %T", got.Data()) {
		return
	}
	assert.Equal(t, int64(0), msg.LastTime)
	assert.Equal(t, params.Path, msg.Path)
	assert.Equal(t, params.PathHash, msg.PathHash)

	// JSON downlink: lastTime is emitted explicitly as 0 (no omitempty), so the client's
	// `if (data.lastTime && …)` guard short-circuits.
	// JSON 下行：lastTime 显式输出为 0（无 omitempty），客户端的 `if (data.lastTime && …)` 守卫因此短路。
	jsonRaw, err := json.Marshal(msg)
	assert.NoError(t, err)
	assert.JSONEq(t,
		`{"lastTime":0,"path":"bz-reader/storage/bz-reader.json.tmp","pathHash":"123456"}`,
		string(jsonRaw))

	// Protobuf downlink: the payload must pass the by-value assertion in protobuf_mapper.go and
	// decode with lastTime 0 (proto3 elides zero-valued int64 on the wire).
	// protobuf 下行：荷载必须通过 protobuf_mapper.go 的按值断言，并解码出 lastTime 0（proto3 在线上省略零值 int64）。
	pbRaw, err := enSendDataPayload(FileDeleteAck, got.Data())
	if assert.NoError(t, err) {
		var pb v1.FileDeleteAckMessage
		if assert.NoError(t, proto.Unmarshal(pbRaw, &pb)) {
			assert.Equal(t, int64(0), pb.LastTime)
			assert.Equal(t, params.Path, pb.Path)
			assert.Equal(t, params.PathHash, pb.PathHash)
		}
	}
}
