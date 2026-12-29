package xjb_ssh_simple

import (
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/0xdevelop/xjbBox/xjb_ssh"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestXJBSSHSimpleHostKeyFilled(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	line := knownhosts.Line([]string{"192.168.1.101"}, key)
	for _, hostKey := range []string{line, line + " <comment>", line + "\n" + line} {
		if !xjbSSHSimpleHostKeyReady(&xjb_ssh.CLIConnectInfo{Address: "192.168.1.101", HostKey: hostKey}) {
			t.Fatalf("filled host key %q rejected", hostKey)
		}
	}
}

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
