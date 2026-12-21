//go:build linux && amd64

package xjb_encryption

/*
#cgo linux,amd64 CFLAGS: -I${SRCDIR}/../libs/xjb/linux
#cgo linux,amd64 LDFLAGS: ${SRCDIR}/../libs/xjb/linux/libxjb.a
*/
import "C"
