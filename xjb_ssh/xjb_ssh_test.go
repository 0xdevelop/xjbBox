package xjb_ssh

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

const xjbSSHTestPwd = "xjb-ssh-test-secret"

func xjbSSHTestSigner(t *testing.T, key any) ssh.Signer {
	t.Helper()
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

func xjbSSHTestEd25519(t *testing.T) ssh.Signer {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return xjbSSHTestSigner(t, key)
}

// xjbSSHTestServer 在回环地址启动带两种主机公钥的 SSH 服务，命令输出为 reply。
func xjbSSHTestServer(t *testing.T, reply string) *CLIConnectInfo {
	t.Helper()
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	config := &ssh.ServerConfig{
		PasswordCallback: func(_ ssh.ConnMetadata, pwd []byte) (*ssh.Permissions, error) {
			if string(pwd) != xjbSSHTestPwd {
				return nil, errors.New("denied")
			}
			return nil, nil
		},
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })

	var hostKeys []string
	for _, signer := range []ssh.Signer{xjbSSHTestEd25519(t), xjbSSHTestSigner(t, ecKey)} {
		config.AddHostKey(signer)
		hostKeys = append(hostKeys, knownhosts.Line([]string{listener.Addr().String()}, signer.PublicKey()))
	}

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go xjbSSHTestServe(conn, config, reply)
		}
	}()

	return &CLIConnectInfo{
		Address:   "127.0.0.1",
		Port:      int64(listener.Addr().(*net.TCPAddr).Port),
		User:      "tester",
		Pwd:       xjbSSHTestPwd,
		HostKey:   strings.Join(hostKeys, "\n"),
		LoginType: SSHLoginTypePWD,
	}
}

func xjbSSHTestServe(conn net.Conn, config *ssh.ServerConfig, reply string) {
	defer conn.Close()
	_, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(requests)
	for newChannel := range channels {
		channel, channelRequests, err := newChannel.Accept()
		if err != nil {
			return
		}
		for request := range channelRequests {
			request.Reply(request.Type == "exec", nil)
			if request.Type == "exec" {
				channel.Write([]byte(reply + "\n"))
				channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
				break
			}
		}
		channel.Close()
	}
}

func xjbSSHTestWithHostKey(info *CLIConnectInfo, hostKey string) *CLIConnectInfo {
	changed := *info
	changed.HostKey = hostKey
	return &changed
}

func xjbSSHTestWrongHostKey(t *testing.T, info *CLIConnectInfo) *CLIConnectInfo {
	address := fmt.Sprintf("%s:%d", info.Address, info.Port)
	return xjbSSHTestWithHostKey(info, knownhosts.Line([]string{address}, xjbSSHTestEd25519(t).PublicKey()))
}

func xjbSSHTestCheckResult(t *testing.T, info *CLIConnectInfo, result *SSHResultInfo, reply string) {
	t.Helper()
	if result == nil || result.Address != info.Address || result.Port != info.Port {
		t.Fatalf("result = %+v; want %s:%d", result, info.Address, info.Port)
	}
	if len(result.ResultData) != 1 || len(result.ResultData[0].CmdResult) != 1 || result.ResultData[0].CmdResult[0].Result != reply {
		t.Fatalf("unexpected command output for port %d; want %q", info.Port, reply)
	}
}

func TestXJBSSHClientRunHostKey(t *testing.T) {
	server := xjbSSHTestServer(t, "one")

	XJBSSHClientRun(server, []string{"pwd"}, func(result *SSHResultInfo, err error) {
		if err != nil {
			t.Fatalf("valid host key: %v", err)
		}
		xjbSSHTestCheckResult(t, server, result, "one")
	})

	XJBSSHClientRun(xjbSSHTestWithHostKey(server, ""), []string{"pwd"}, func(result *SSHResultInfo, err error) {
		if result != nil || err == nil || !strings.Contains(err.Error(), "缺少主机公钥") {
			t.Fatalf("missing host key = %v, %v", result, err)
		}
	})

	XJBSSHClientRun(xjbSSHTestWrongHostKey(t, server), []string{"pwd"}, func(result *SSHResultInfo, err error) {
		var keyErr *knownhosts.KeyError
		if result != nil || !errors.As(err, &keyErr) || len(keyErr.Want) == 0 {
			t.Fatalf("mismatched host key = %v, %v", result, err)
		}
	})
}

func TestXJBSSHClientRunDualAddress(t *testing.T) {
	first, second := xjbSSHTestServer(t, "first"), xjbSSHTestServer(t, "second")
	missing := xjbSSHTestWithHostKey(first, "")
	mismatched := xjbSSHTestWrongHostKey(t, second)

	const missingErr, mismatchErr = "缺少主机公钥", "knownhosts: key mismatch"
	cases := []struct {
		name    string
		infos   []*CLIConnectInfo
		replies []string // 空串表示该地址应失败
		wants   []string
	}{
		{"all ok", []*CLIConnectInfo{first, second}, []string{"first", "second"}, []string{"", ""}},
		{"mixed", []*CLIConnectInfo{missing, second, mismatched, first}, []string{"", "second", "", "first"}, []string{missingErr, "", mismatchErr, ""}},
		{"all failed", []*CLIConnectInfo{missing, mismatched}, []string{"", ""}, []string{missingErr, mismatchErr}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			var results []*SSHResultInfo
			var err error
			XJBSSHClientRunDualAddress(tc.infos, []string{"pwd"}, func(r []*SSHResultInfo, e error) {
				calls++
				results, err = r, e
			})
			if calls != 1 || len(results) != len(tc.infos) {
				t.Fatalf("calls = %d, results = %d; want 1, %d", calls, len(results), len(tc.infos))
			}

			var wantErrs [][2]string
			for i, info := range tc.infos {
				if tc.wants[i] == "" {
					xjbSSHTestCheckResult(t, info, results[i], tc.replies[i])
					continue
				}
				if results[i] != nil {
					t.Fatalf("results[%d] = %+v; want nil", i, results[i])
				}
				wantErrs = append(wantErrs, [2]string{fmt.Sprintf("[%d] %s:%d", i, info.Address, info.Port), tc.wants[i]})
			}
			if len(wantErrs) == 0 {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("error = nil; want connection failures")
			}
			lines := strings.Split(err.Error(), "\n")
			if len(lines) != len(wantErrs) {
				t.Fatalf("error = %q; want %d failures", err, len(wantErrs))
			}
			for i, want := range wantErrs {
				if !strings.Contains(lines[i], want[0]) || !strings.Contains(lines[i], want[1]) {
					t.Fatalf("error[%d] = %q; want %q and %q", i, lines[i], want[0], want[1])
				}
			}
			var keyErr *knownhosts.KeyError
			if !errors.As(err, &keyErr) {
				t.Fatalf("error %q does not wrap *knownhosts.KeyError", err)
			}
		})
	}
}

func TestXJBSSHClientRunDualAddressKeepsSecret(t *testing.T) {
	server := xjbSSHTestServer(t, "one")
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(key, "")
	if err != nil {
		t.Fatal(err)
	}
	privateKey := string(pem.EncodeToMemory(block))
	keyBody := strings.Split(privateKey, "\n")[1]

	wrongPwd := *server
	wrongPwd.Pwd = xjbSSHTestPwd + "-wrong"
	certLogin := *server
	certLogin.LoginType, certLogin.Pwd = SSHLoginTypeCert, privateKey
	certMissing := *xjbSSHTestWithHostKey(&certLogin, "")
	certInvalid := certLogin
	certInvalid.Pwd = keyBody

	XJBSSHClientRunDualAddress([]*CLIConnectInfo{&wrongPwd, &certLogin, &certMissing, &certInvalid}, []string{"pwd"}, func(_ []*SSHResultInfo, err error) {
		if err == nil || len(strings.Split(err.Error(), "\n")) != 4 {
			t.Fatalf("error = %v; want 4 failures", err)
		}
		if strings.Contains(err.Error(), xjbSSHTestPwd) || strings.Contains(err.Error(), keyBody) {
			t.Fatal("error exposes credentials")
		}
	})
}
