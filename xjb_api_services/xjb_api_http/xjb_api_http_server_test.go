package xjb_api_http

import (
	"net"
	"net/http"
	"strconv"
	"testing"
)

// Stop 返回后端口必须已经释放，即使刚启动就停止。
func TestStopReleasesThePortBeforeReturning(t *testing.T) {
	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := reserved.Addr().(*net.TCPAddr).Port
	if err = reserved.Close(); err != nil {
		t.Fatal(err)
	}
	server := XJBAPIHTTPServer{Name: "test", Scheme: "http"}
	for round := range 300 {
		if err = server.Start("127.0.0.1", port, http.NotFoundHandler()); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		server.Stop()
		listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			t.Fatalf("round %d: port is still in use after Stop: %v", round, err)
		}
		_ = listener.Close()
	}
}
