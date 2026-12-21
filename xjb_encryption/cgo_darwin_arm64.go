//go:build darwin && arm64

package xjb_encryption

/*
#cgo darwin,arm64 CFLAGS: -I${SRCDIR}/../libs/xjb/darwin
#cgo darwin,arm64 LDFLAGS: ${SRCDIR}/../libs/xjb/darwin/libxjb_arm64.a
*/
import "C"
