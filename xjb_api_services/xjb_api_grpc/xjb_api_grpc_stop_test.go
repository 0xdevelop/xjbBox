package xjb_api_grpc

import (
	"net"
	"strconv"
	"testing"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_config"
)

// 停止后端口必须已经释放，即使刚启动就停止。
func TestStopReleasesThePortBeforeReturning(t *testing.T) {
	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := reserved.Addr().(*net.TCPAddr).Port
	if err = reserved.Close(); err != nil {
		t.Fatal(err)
	}
	for round := range 300 {
		if err = StartAPIServiceWithGRPC(&xjb_api_config.XJBAPIConfigGRPC{Enabled: true, BindAddress: "127.0.0.1", Port: port}); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		StopAPIServiceWithGRPC()
		listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			t.Fatalf("round %d: port is still in use after stop: %v", round, err)
		}
		_ = listener.Close()
	}
}
