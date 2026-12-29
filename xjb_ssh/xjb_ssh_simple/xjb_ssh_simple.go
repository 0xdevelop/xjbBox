// Package xjb_ssh_simple 是 xjb_ssh 的调用示例。
//
// 运行前把示例里的 <待替换公钥> 换成已核验的主机公钥，未替换时只提示、不连接。
//
// HostKey 必填（JSON 字段 host_key），内容是已核验的 known_hosts 整行，不是文件路径，也不能省略行首主机。
// 行首主机须与 Address 一致，非 22 端口写成 [主机]:端口：
//
//	192.168.1.101 ecdsa-sha2-nistp256 <公钥>
//	[192.168.1.101]:2222 ecdsa-sha2-nistp256 <公钥>
//
// 服务器有多种主机公钥时全部填入，用换行分隔，只填其中一种可能报 knownhosts: key mismatch。
// 可在目标服务器的可信控制台上生成，把开头的主机换成实际连接地址：
//
//	awk '{print "192.168.1.101", $1, $2}' /etc/ssh/ssh_host_*_key.pub
//
// ssh-keyscan 不验证对方身份，使用其输出前须逐一核对指纹与服务器上 ssh-keygen -lf 的结果一致。
package xjb_ssh_simple

import (
	"fmt"
	"strings"

	"github.com/0xdevelop/xjbBox/xjb_ssh"
)

const xjbSSHSimpleHostKeyTodo = "<待替换公钥>"

// xjbSSHSimpleHostKeyReady 检查 HostKey 是否已替换，未替换时提示并返回 false。
func xjbSSHSimpleHostKeyReady(infos ...*xjb_ssh.CLIConnectInfo) bool {
	ready := true
	for _, info := range infos {
		if strings.Contains(info.HostKey, xjbSSHSimpleHostKeyTodo) {
			fmt.Printf("\n请先把 %s 的 HostKey 换成已核验的 known_hosts 记录: %s", info.Address, info.HostKey)
			ready = false
		}
	}
	return ready
}

// SimpleAddressOfOne 单地址示例
func SimpleAddressOfOne() {
	var commands []string
	commands = append(commands, "pwd")
	for i := 0; i < 100; i++ {
		commands = append(commands, "ls")
	}

	connectInfo := &xjb_ssh.CLIConnectInfo{
		Address:   "192.168.1.101",
		Port:      22,
		User:      "root",
		Pwd:       "root",
		HostKey:   "192.168.1.101 ecdsa-sha2-nistp256 " + xjbSSHSimpleHostKeyTodo,
		LoginType: xjb_ssh.SSHLoginTypePWD,
	}
	if !xjbSSHSimpleHostKeyReady(connectInfo) {
		return
	}

	xjb_ssh.XJBSSHClientRun(connectInfo, commands, func(result *xjb_ssh.SSHResultInfo, err error) {
		if err != nil {
			fmt.Printf("\nresult Error = %s", err)
		}
	})

}

// SimpleAddressOfDual 多地址示例
func SimpleAddressOfDual() {

	var commands []string
	for i := 0; i < 100; i++ {
		commands = append(commands, "ls")
	}

	var address []*xjb_ssh.CLIConnectInfo

	address = append(address, &xjb_ssh.CLIConnectInfo{
		Address: "192.168.1.101",
		Port:    22,
		User:    "root",
		Pwd:     "root",
		HostKey: "192.168.1.101 ecdsa-sha2-nistp256 " + xjbSSHSimpleHostKeyTodo,
	})

	address = append(address, &xjb_ssh.CLIConnectInfo{
		Address: "192.168.1.102",
		Port:    22,
		User:    "root",
		Pwd:     "root",
		HostKey: "192.168.1.102 ecdsa-sha2-nistp256 " + xjbSSHSimpleHostKeyTodo,
	})

	address = append(address, &xjb_ssh.CLIConnectInfo{
		Address: "192.168.1.103",
		Port:    22,
		User:    "root",
		Pwd:     "root",
		HostKey: "192.168.1.103 ecdsa-sha2-nistp256 " + xjbSSHSimpleHostKeyTodo,
	})

	if !xjbSSHSimpleHostKeyReady(address...) {
		return
	}

	xjb_ssh.XJBSSHClientRunDualAddress(address, commands, func(results []*xjb_ssh.SSHResultInfo, err error) {

		if err != nil {
			fmt.Printf("\nresult Error = %s", err)
		}
		// 部分失败时，其余地址的结果仍可用
		for i, result := range results {
			if result == nil {
				continue
			}
			fmt.Printf("\n[%d] %s:%d done", i, result.Address, result.Port)
		}
	})
}
