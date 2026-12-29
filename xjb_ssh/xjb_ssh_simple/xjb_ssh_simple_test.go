package xjb_ssh_simple

import (
	"io"
	"os"
	"strings"
	"testing"
)

// TestXJBSSHSimpleRequiresHostKey 固定无参签名，并确认占位公钥未替换时只提示、不连接。
func TestXJBSSHSimpleRequiresHostKey(t *testing.T) {
	cases := []struct {
		run  func()
		want int
	}{
		{SimpleAddressOfOne, 1},
		{SimpleAddressOfDual, 3},
	}
	for _, tc := range cases {
		reader, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		stdout := os.Stdout
		os.Stdout = writer
		tc.run()
		os.Stdout = stdout
		writer.Close()
		out, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(string(out), "请先把"); got != tc.want || strings.Contains(string(out), "result Error") {
			t.Fatalf("output = %q; want %d reminders and no connection", out, tc.want)
		}
	}
}
