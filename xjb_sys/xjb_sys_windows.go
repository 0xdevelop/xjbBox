//go:build windows

package xjb_sys

/*
#cgo LDFLAGS: -lole32 -loleaut32 -lwbemuuid

#include <stdlib.h>
#define COBJMACROS
#include <windows.h>
#include <wbemcli.h>

// wmiQuery 连接本机 ROOT\CIMV2 执行一条 WQL，把结果集第一行指定属性的字符串写入 out。
// WMI 从 Windows 2000 起就在，普通用户对硬件类有读权限，读到的是固件上报的值，不经过注册表。
// 成功返回 0。
static int wmiQuery(const wchar_t *wql, const wchar_t *prop, wchar_t *out, int outLen) {
    HRESULT hr;
    IWbemLocator *locator = NULL;
    IWbemServices *services = NULL;
    IEnumWbemClassObject *enumerator = NULL;
    IWbemClassObject *obj = NULL;
    BSTR query = NULL;
    VARIANT value;
    int rc = -1;

    VariantInit(&value);
    hr = CoInitializeEx(NULL, COINIT_MULTITHREADED);
    if (FAILED(hr) && hr != RPC_E_CHANGED_MODE) {
        return rc;
    }
    CoInitializeSecurity(NULL, -1, NULL, NULL, RPC_C_AUTHN_LEVEL_DEFAULT,
                         RPC_C_IMP_LEVEL_IMPERSONATE, NULL, EOAC_NONE, NULL);

    hr = CoCreateInstance(&CLSID_WbemLocator, NULL, CLSCTX_INPROC_SERVER,
                           &IID_IWbemLocator, (void **)&locator);
    if (FAILED(hr)) {
        goto done;
    }
    hr = locator->lpVtbl->ConnectServer(locator, L"ROOT\\CIMV2", NULL, NULL, NULL, 0,
                                         NULL, NULL, &services);
    if (FAILED(hr)) {
        goto done;
    }
    hr = CoSetProxyBlanket((IUnknown *)services, RPC_C_AUTHN_WINNT, RPC_C_AUTHZ_NONE,
                            NULL, RPC_C_AUTHN_LEVEL_CALL, RPC_C_IMP_LEVEL_IMPERSONATE,
                            NULL, EOAC_NONE);
    if (FAILED(hr)) {
        goto done;
    }

    query = SysAllocString(wql);
    hr = services->lpVtbl->ExecQuery(services, L"WQL", query,
                                      WBEM_FLAG_FORWARD_ONLY | WBEM_FLAG_RETURN_IMMEDIATELY,
                                      NULL, &enumerator);
    if (FAILED(hr)) {
        goto done;
    }
    {
        ULONG returned = 0;
        hr = enumerator->lpVtbl->Next(enumerator, 5000, 1, &obj, &returned);
        if (FAILED(hr) || returned == 0) {
            goto done;
        }
    }
    hr = obj->lpVtbl->Get(obj, prop, 0, &value, NULL, NULL);
    if (FAILED(hr) || value.vt != VT_BSTR || value.bstrVal == NULL) {
        goto done;
    }
    wcsncpy(out, value.bstrVal, outLen - 1);
    out[outLen - 1] = L'\0';
    rc = 0;

done:
    VariantClear(&value);
    if (query != NULL) SysFreeString(query);
    if (obj != NULL) obj->lpVtbl->Release(obj);
    if (enumerator != NULL) enumerator->lpVtbl->Release(enumerator);
    if (services != NULL) services->lpVtbl->Release(services);
    if (locator != NULL) locator->lpVtbl->Release(locator);
    CoUninitialize();
    return rc;
}
*/
import "C"
import (
	"strings"
	"unicode/utf16"
	"unsafe"
)

// windowsSerial 通过 WMI 取硬件序列号。
func windowsSerial(class, property string) string {
	return wmiFirstValue(class, property)
}

// wmiFirstValue 取一个 WMI 类的一个字符串属性的第一条记录。读不到时返回空字符串。
func wmiFirstValue(class, property string) string {
	wql := "SELECT " + property + " FROM " + class
	cwql := stringToWChar(wql)
	defer C.free(unsafe.Pointer(cwql))
	cprop := stringToWChar(property)
	defer C.free(unsafe.Pointer(cprop))

	buf := make([]uint16, 256)
	rc := C.wmiQuery(cwql, cprop, (*C.wchar_t)(unsafe.Pointer(&buf[0])), C.int(len(buf)))
	if rc != 0 {
		return ""
	}
	n := 0
	for n < len(buf) && buf[n] != 0 {
		n++
	}
	return strings.TrimSpace(string(utf16.Decode(buf[:n])))
}

func stringToWChar(s string) *C.wchar_t {
	encoded := utf16.Encode([]rune(s + "\x00"))
	size := C.size_t(len(encoded) * 2)
	ptr := C.malloc(size)
	C.memcpy(ptr, unsafe.Pointer(&encoded[0]), size)
	return (*C.wchar_t)(ptr)
}
