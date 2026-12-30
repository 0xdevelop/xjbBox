// Package xjb_api_auth implements protocol-neutral Auth abilities.
package xjb_api_auth

import (
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_api_key"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_register"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_session"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_verify_code"
)

func LoadAPIMethods() {
	xjb_api_auth_verify_code.LoadAPIMethods()
	xjb_api_auth_register.LoadAPIMethods()
	xjb_api_auth_session.LoadAPIMethods()
	xjb_api_auth_api_key.LoadAPIMethods()
}
