package xjb_api_method

import (
	"fmt"
	"slices"
	"strings"
)

// XJBAPIMethods 是一组方法，供开发者在代码里查看。它含有准入方式等内部信息，不要经接口返回给调用方。
type XJBAPIMethods []XJBAPIMethod

// ByAccess 取出指定准入方式的方法。
func (methods XJBAPIMethods) ByAccess(access XJBAPIMethodAccess) XJBAPIMethods {
	return slices.DeleteFunc(slices.Clone(methods), func(method XJBAPIMethod) bool { return method.Access != access })
}

// String 按准入方式分组列出全部方法，可以直接打印。
func (methods XJBAPIMethods) String() string {
	var text strings.Builder
	for _, group := range []struct {
		access XJBAPIMethodAccess
		title  string
	}{
		{XJBAPIMethodAccessPublic, "无需鉴权"},
		{XJBAPIMethodAccessLogin, "登录后可用"},
		{XJBAPIMethodAccessAPIKey, "登录或 API key 可用"},
	} {
		members := methods.ByAccess(group.access)
		fmt.Fprintf(&text, "%s（%s）%d 个\n", group.access, group.title, len(members))
		for _, method := range members {
			mark := ""
			if method.Async {
				mark = " [异步]"
			}
			fmt.Fprintf(&text, "  %-28s %s%s\n", method.Name, method.Description, mark)
		}
	}
	return text.String()
}
