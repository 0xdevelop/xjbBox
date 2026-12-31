package xjb_api_method

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_error_code"
	"github.com/google/jsonschema-go/jsonschema"
)

// New 用一个普通函数定义方法：入参结构体 In 决定 InputSchema，调用前自动校验并解码。
//
// 字段名取 json 标签，说明取 jsonschema 标签；带 omitempty 的字段可选，其余必填，未声明的参数会被拒绝。
// In 不合适时错误记在方法里，由启动时的注册统一返回。
func New[In, Out any](access XJBAPIMethodAccess, name string, description string, execute func(ctx context.Context, input In) (Out, error)) XJBAPIMethod {
	method := XJBAPIMethod{Name: name, Description: description, Access: access}
	schema, err := jsonschema.For[In](nil)
	if err != nil {
		method.invalid = fmt.Errorf("input type: %w", err)
		return method
	}
	validator, err := schema.Resolve(nil)
	if err != nil {
		method.invalid = fmt.Errorf("input type: %w", err)
		return method
	}
	if method.InputSchema, err = schemaMap(schema); err != nil {
		method.invalid = fmt.Errorf("input type: %w", err)
		return method
	}
	if execute == nil {
		return method
	}
	method.Execute = func(ctx context.Context, arguments map[string]interface{}) (interface{}, error) {
		if arguments == nil {
			arguments = map[string]interface{}{}
		}
		if err := validator.Validate(arguments); err != nil {
			return nil, invalidArguments(err)
		}
		var input In
		encoded, err := json.Marshal(arguments)
		if err != nil {
			return nil, err
		}
		if json.Unmarshal(encoded, &input) != nil {
			// 解码错误带有 Go 的结构体名和类型名，不能给调用方看。
			return nil, invalidArguments(errors.New("a value is out of range"))
		}
		return execute(ctx, input)
	}
	return method
}

func schemaMap(schema *jsonschema.Schema) (map[string]interface{}, error) {
	encoded, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	var decoded map[string]interface{}
	err = json.Unmarshal(encoded, &decoded)
	return decoded, err
}

// 校验库的错误带有逐层路径，如 validating root: validating /properties/limit: type: …，只留参数名和原因。
var validationPath = strings.NewReplacer("validating root: ", "", "validating /properties/", "", "required: missing properties: ", "missing ",
	"unexpected additional properties ", "unknown ")

// invalidArguments 沿用通用错误码，并告诉调用方具体哪里不对。
func invalidArguments(cause error) error {
	return &xjb_api_error_code.XJBAPIError{
		Code:    xjb_api_error_code.InvalidArguments,
		Message: xjb_api_error_code.ErrInvalidArguments.Message + ": " + validationPath.Replace(cause.Error()),
	}
}
