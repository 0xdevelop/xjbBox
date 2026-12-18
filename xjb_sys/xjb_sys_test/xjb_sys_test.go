package xjb_sys_test

import (
	"fmt"
	"testing"

	"github.com/0xdevelop/xjbBox/xjb_sys"
)

func TestNameGetHardInfo(t *testing.T) {
	hardInfo := xjb_sys.XJBGetHardInfo()
	fmt.Printf("aHardInfo:%s", hardInfo)
}
