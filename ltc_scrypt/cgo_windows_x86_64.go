//go:build windows && amd64

package ltc_scrypt

/*
#cgo windows,amd64 CFLAGS: -I${SRCDIR}/../libs/xjb/windows
#cgo windows,amd64 LDFLAGS: ${SRCDIR}/../libs/xjb/windows/libxjb.a
*/
import "C"
