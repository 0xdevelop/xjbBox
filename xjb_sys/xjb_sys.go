// Package xjb_sys 读取本机硬件信息，含 CPU、主板、硬盘和 BIOS 序列号。
package xjb_sys

import (
	"os/exec"
	"runtime"
	"strings"

	"github.com/tidwall/gjson"
)

type XJBHardInfo struct {
	CPUNumber       string `json:"cpu_number"`
	DiskNumber      string `json:"disk_number"`
	BaseBoardNumber string `json:"base_board_number"`
	BiosNumber      string `json:"bios_number"`
}

// XJBGetHardInfo 获取自定义唯一硬件号
func XJBGetHardInfo() *XJBHardInfo {
	aHardInfo := &XJBHardInfo{
		CPUNumber:       XJBGetCPUNo(),
		DiskNumber:      XJBGetDiskNo(),
		BaseBoardNumber: XJBGetBaseBoardNo(),
		BiosNumber:      XJBGetBiosNo(),
	}
	return aHardInfo
}

// XJBGetHardUUIDFromMacOS 获取Mac 系统的 UUID
func XJBGetHardUUIDFromMacOS() string {
	as := ""
	if runtime.GOOS == "darwin" {
		cmd := exec.Command("system_profiler", "SPHardwareDataType", "-json", "-detailLevel", "basic")
		nob, err := cmd.CombinedOutput()
		if err != nil {
			return ""
		}
		as = gjson.ParseBytes(nob).Get("SPHardwareDataType.0.platform_UUID").Str
	}
	return as
}

// XJBGetProvisioningHardUUIDFromMacOS 获取Mac系统的ProvisionUUID
func XJBGetProvisioningHardUUIDFromMacOS() string {
	as := ""
	if runtime.GOOS == "darwin" {
		cmd := exec.Command("system_profiler", "SPHardwareDataType", "-json", "-detailLevel", "basic")
		nob, err := cmd.CombinedOutput()
		if err != nil {
			return ""
		}
		as = gjson.ParseBytes(nob).Get("SPHardwareDataType.0.provisioning_UDID").Str
	}
	return as
}

// XJBGetDeviceSNFromMacOS 获取Mac的SN号
func XJBGetDeviceSNFromMacOS() string {
	as := ""
	if runtime.GOOS == "darwin" {
		cmd := exec.Command("system_profiler", "SPHardwareDataType", "-json", "-detailLevel", "basic")
		nob, err := cmd.CombinedOutput()
		if err != nil {
			return ""
		}
		as = gjson.ParseBytes(nob).Get("SPHardwareDataType.0.serial_number").Str
	}
	return as
}

// XJBGetDiskNoWithMac 获取Mac 硬盘序列号
func XJBGetDiskNoWithMac() string {
	as := ""
	if runtime.GOOS == "darwin" {
		cmd := exec.Command("system_profiler", "SPNVMeDataType", "-json", "-detailLevel", "basic")
		nob, err := cmd.CombinedOutput()
		if err != nil {
			return ""
		}
		as = gjson.ParseBytes(nob).Get("SPNVMeDataType.0._items.0.device_serial").Str
	}
	return as
}

func XJBGetDiskNo() (disk_seria_number string) {
	diskNo := ""
	if runtime.GOOS == "darwin" {
		diskNo = XJBGetDiskNoWithMac()
	} else if runtime.GOOS == "linux" {
		diskNo = linuxCommandFirstLine("lsblk", "-ndo", "SERIAL")
	} else if runtime.GOOS == "windows" {
		diskNo = windowsSerial("Win32_DiskDrive", "SerialNumber")
	}

	return diskNo
}

func XJBGetCPUNo() (cpu_id string) {
	var cpuid = ""

	if runtime.GOOS == "darwin" {
		cpuid = XJBGetDeviceSNFromMacOS()
	} else if runtime.GOOS == "linux" {
		cpuid = linuxCommandFirstLine("cat", "/etc/machine-id")
	} else if runtime.GOOS == "windows" {
		cpuid = windowsSerial("Win32_Processor", "ProcessorId")
	}

	return cpuid
}

func XJBGetBaseBoardNo() (baseboard_id string) {
	var boardNo = ""

	if runtime.GOOS == "darwin" {
		boardNo = XJBGetProvisioningHardUUIDFromMacOS()
	} else if runtime.GOOS == "linux" {
		boardNo = linuxCommandFirstLine("dmidecode", "-s", "baseboard-serial-number")
	} else if runtime.GOOS == "windows" {
		boardNo = windowsSerial("Win32_BaseBoard", "SerialNumber")
	}
	return boardNo
}

func XJBGetBiosNo() (bios_no string) {

	var biosNo = ""
	if runtime.GOOS == "darwin" {
		biosNo = XJBGetHardUUIDFromMacOS()
	} else if runtime.GOOS == "linux" {
		biosNo = linuxCommandFirstLine("dmidecode", "-s", "system-uuid")
	} else if runtime.GOOS == "windows" {
		biosNo = windowsSerial("Win32_BIOS", "SerialNumber")
	}
	return biosNo
}

// linuxCommandFirstLine 跑一条系统命令，返回第一条非空输出。命令不存在或没有输出时返回空字符串。
func linuxCommandFirstLine(name string, args ...string) string {
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			return line
		}
	}
	return ""
}
