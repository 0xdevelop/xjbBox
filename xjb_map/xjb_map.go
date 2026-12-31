// Package xjb_map 提供 map 的键读取。
package xjb_map

func XJBMapGetAllKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
