// Package xjb_api_error_code defines stable business errors returned by API methods.
package xjb_api_error_code

import "errors"

const (
	Success = 0

	MethodNotFound           = 10001
	MethodNotSupported       = 10002
	InvalidArguments         = 10003
	PermissionDenied         = 10004
	VerifyCodeDeliveryFailed = 10005
)

type XJBAPIError struct {
	Code    int
	Message string
}

func (err *XJBAPIError) Error() string {
	return err.Message
}

// As 取出业务错误。空指针和误填成功码 0 的错误不算业务错误，按内部错误处理，避免失败被当成成功返回。
func As(err error) (*XJBAPIError, bool) {
	var businessError *XJBAPIError
	if !errors.As(err, &businessError) || businessError == nil || businessError.Code == Success {
		return nil, false
	}
	return businessError, true
}

var (
	ErrMethodNotFound = &XJBAPIError{
		Code:    MethodNotFound,
		Message: "method not found",
	}
	ErrMethodNotSupported = &XJBAPIError{
		Code:    MethodNotSupported,
		Message: "method is not supported",
	}
	ErrInvalidArguments = &XJBAPIError{
		Code:    InvalidArguments,
		Message: "invalid arguments",
	}
	ErrPermissionDenied = &XJBAPIError{
		Code:    PermissionDenied,
		Message: "permission denied",
	}
	ErrVerifyCodeDeliveryFailed = &XJBAPIError{
		Code:    VerifyCodeDeliveryFailed,
		Message: "verification code delivery failed",
	}
)
