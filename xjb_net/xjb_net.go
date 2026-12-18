/*
Package xjb_net 网络工具
*/
package xjb_net

import (
	"net"
	"os/exec"
	"strings"

	"github.com/0xdevelop/xjbBox/xjb_string"
)

// XJBGetLocalIPV4WithCurrentActive 获取当前活动网卡的IPV4地址
func XJBGetLocalIPV4WithCurrentActive() string {
	// 尝试连接到公共地址但不发送数据
	conn, err := net.Dial("udp", "1.1.1.1:80")
	if err != nil {
		return ""
	}
	defer conn.Close()

	localAddr := conn.LocalAddr().(*net.UDPAddr)

	return localAddr.IP.String()
}

// XJBGetPublicIPV4 获取公网IP
func XJBGetPublicIPV4() string {
	curl := exec.Command("curl", "https://ipinfo.io/ip")
	out, err := curl.Output()
	if err != nil {
		return ""
	}
	aStr := xjb_string.XJBBytes2String(out)
	return aStr
}

// XJBGetRandomTag 获取基于公网IP的随机字符
func XJBGetRandomTag() string {
	if sArr := strings.Split(XJBGetPublicIPV4(), "."); len(sArr) == 4 {
		ak := sArr[len(sArr)-1] + "x" + sArr[0]
		return ak
	}
	return ""
}
