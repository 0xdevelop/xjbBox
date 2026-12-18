package xjb_cmd_test

import (
	"fmt"
	"testing"

	"github.com/0xdevelop/xjbBox/xjb_cmd"
)

func TestXJBCmd_ExecuteCommands(t *testing.T) {
	cmdMap := map[string]string{
		"git_commit_hash":      "git show -s --format=%H",
		"git_commit_time":      "git show -s --format=\"%ci\" | cut -d ' ' -f 1,2",
		"build_os":             "go env GOOS",
		"go_version":           "go version | awk '{print $3}'",
		"check_custom_service": "ls /etc/systemd/system | grep custom_service.service",
	}

	cmdRes := xjb_cmd.RunWith(cmdMap)

	if cmdRes != nil {
		for cmd_key, cmd_value := range cmdRes {

			fmt.Printf("[%s]---[%v] \n\n", cmd_key, cmd_value)
		}

	}
}
