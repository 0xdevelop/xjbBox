package xjb_api_method

import (
	"context"
	"time"
)

// XJBAPIMethodResult 是一次方法执行的结果，交给宿主的 BeforeReturn 回调。
type XJBAPIMethodResult struct {
	Method string
	// Arguments 不含鉴权凭证，但 auth.* 方法的参数和返回值里有密码、令牌，不要整体写日志。
	Arguments map[string]interface{}
	Value     interface{}
	// Err 是方法返回的原始错误。内部错误的原因在这里看得到，返回给调用方时仍会隐藏。
	Err     error
	Elapsed time.Duration
}

// BeforeReturn 在方法执行完、结果返回之前执行，它的返回值就是最终结果。
type BeforeReturn func(ctx context.Context, result XJBAPIMethodResult) (interface{}, error)

// WithBeforeReturn 让每个方法执行完都先经过 callback。callback 为 nil 时原样返回。
func WithBeforeReturn(methods []XJBAPIMethod, callback BeforeReturn) []XJBAPIMethod {
	if callback == nil {
		return methods
	}
	wrapped := make([]XJBAPIMethod, len(methods))
	for index, method := range methods {
		if execute := method.Execute; execute != nil {
			method.Execute = func(ctx context.Context, arguments map[string]interface{}) (interface{}, error) {
				begin := time.Now()
				value, err := execute(ctx, arguments)
				return callback(ctx, XJBAPIMethodResult{
					Method: method.Name, Arguments: arguments, Value: value, Err: err, Elapsed: time.Since(begin),
				})
			}
		}
		wrapped[index] = method
	}
	return wrapped
}
