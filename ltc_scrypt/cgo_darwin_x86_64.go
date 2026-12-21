//go:build darwin && amd64

package ltc_scrypt

/*
#cgo darwin,amd64 CFLAGS: -I${SRCDIR}/../libs/xjb/darwin
#cgo darwin,amd64 LDFLAGS: ${SRCDIR}/../libs/xjb/darwin/libxjb.a
*/
import "C"
