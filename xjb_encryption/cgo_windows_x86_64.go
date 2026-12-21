//go:build windows && amd64

package xjb_encryption

/*
#cgo windows,amd64 CFLAGS: -I${SRCDIR}/../libs/xjb/windows
#cgo windows,amd64 LDFLAGS: ${SRCDIR}/../libs/xjb/windows/libxjb.a
*/
import "C"
