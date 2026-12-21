//go:build linux && arm64

package xjb_encryption

/*
#cgo linux,arm64 CFLAGS: -I${SRCDIR}/../libs/xjb/linux
#cgo linux,arm64 LDFLAGS: ${SRCDIR}/../libs/xjb/linux/libxjb_arm64.a
*/
import "C"
