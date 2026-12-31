// Package xjb_struct 提供结构体到 map 的转换。
package xjb_struct

import "reflect"

func StructToMap(obj interface{}) map[string]interface{} {
	result := make(map[string]interface{})
	val := reflect.ValueOf(obj)

	if val.Kind() == reflect.Ptr {
		val = val.Elem()
	}

	for i := 0; i < val.NumField(); i++ {
		field := val.Type().Field(i)
		value := val.Field(i).Interface()

		key := field.Tag.Get("json")
		if key == "" {
			key = field.Name
		}
		result[key] = value
	}

	return result
}
