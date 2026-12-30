// Package xjb_api_auth_profile 提供用户维护自己资料的方法。用户名是注册时确定的标识，不能修改。
package xjb_api_auth_profile

import (
	"context"
	"errors"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_common"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_session"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_database"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_error_code"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_method"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_user"
)

const MethodNicknameChange = "user.nickname.change"

// APIMethods 返回本域提供的方法。
func APIMethods() []xjb_api_method.XJBAPIMethod {
	return []xjb_api_method.XJBAPIMethod{{
		Name:        MethodNicknameChange,
		Description: "修改我的昵称",
		InputSchema: xjb_api_auth_common.InputSchema(
			map[string]interface{}{"nick_name": xjb_api_auth_common.StringSchema("", 1, 32)}, "nick_name",
		),
		Execute: UserNicknameChange,
	}}
}

func UserNicknameChange(ctx context.Context, params map[string]interface{}) (interface{}, error) {
	nickName, ok := xjb_api_auth_common.RequiredRawString(params, "nick_name")
	if !ok || !xjb_api_auth_common.HasOnlyKeys(params, "nick_name") {
		return nil, xjb_api_error_code.ErrInvalidArguments
	}
	caller, err := xjb_api_auth_session.Caller(ctx)
	if err != nil {
		return nil, err
	}
	db, err := xjb_api_database.GormDB(ctx)
	if err != nil {
		return nil, err
	}
	user, err := xjb_api_user.ChangeNickName(db, caller.UserID, nickName)
	if errors.Is(err, xjb_api_user.ErrInvalidNickName) {
		return nil, xjb_api_error_code.ErrInvalidArguments
	}
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"user": user}, nil
}
