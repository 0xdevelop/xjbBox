/*
Package xjb_cmd 本地命令行工具
*/
package xjb_cmd

import (
	"bytes"
	"os/exec"
	"runtime"
	"sync"

	"github.com/0xdevelop/xjbBox/xjb_encoding"
	"github.com/0xdevelop/xjbBox/xjb_string"
)

var rc_wg sync.WaitGroup
var mutex sync.Mutex // 添加一个互斥锁来保护普通map

type gtCmd struct {
	results map[string]string
}

func RunWith(CommandMap map[string]string) map[string]string {
	gcmd := &gtCmd{
		results: make(map[string]string),
	}

	for key, command := range CommandMap {
		rc_wg.Add(1)
		go gcmd.execute(key, command)
	}
	rc_wg.Wait()
	return gcmd.results
}

func (gcmd *gtCmd) execute(key string, command string) {
	defer rc_wg.Done()
	var cmd *exec.Cmd
	switch os := runtime.GOOS; os {
	case "windows":
		git_bash_path := GetWindowsGitBashPath()
		if git_bash_path == "" {
		} else {
			cmd = exec.Command(git_bash_path, "-c", command)
		}
	case "darwin":
		cmd = exec.Command("/bin/zsh", "-c", command)
	default:
		cmd = exec.Command("/bin/bash", "-c", command)
	}

	var out bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr

	err := cmd.Run()

	result := out.String()
	if err != nil {
		result = stderr.String()
	}

	if runtime.GOOS == "windows" {
		result, _ = xjb_encoding.ConvertToUTF8UsedLocalENV(result)
	}

	// 使用mutex保护对results map的写入
	mutex.Lock()
	xjb_string.DelStringEndNewlines(&result)
	gcmd.results[key] = result
	mutex.Unlock()
}
