// Package xjb_ssh_simple 是 xjb_ssh 的调用示例。
package xjb_ssh_simple

import (
	"fmt"

	"github.com/0xdevelop/xjbBox/xjb_ssh"
)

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
		LoginType: xjb_ssh.SSHLoginTypePWD,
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
	})

	address = append(address, &xjb_ssh.CLIConnectInfo{
		Address: "192.168.1.102",
		Port:    22,
		User:    "root",
		Pwd:     "root",
	})

	address = append(address, &xjb_ssh.CLIConnectInfo{
		Address: "192.168.1.103",
		Port:    22,
		User:    "root",
		Pwd:     "root",
	})

	xjb_ssh.XJBSSHClientRunDualAddress(address, commands, func(results []*xjb_ssh.SSHResultInfo, err error) {

		if err != nil {
			fmt.Printf("\nresult Error = %s", err)
		}
	})
}
