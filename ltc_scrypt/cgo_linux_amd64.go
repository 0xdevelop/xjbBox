//go:build linux && amd64

package ltc_scrypt

/*
#cgo linux,amd64 CFLAGS: -I${SRCDIR}/../libs/xjb/linux
#cgo linux,amd64 LDFLAGS: ${SRCDIR}/../libs/xjb/linux/libxjb.a
*/
import "C"
