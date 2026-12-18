package xjb_encryption_test

import (
	"fmt"
	"testing"

	"github.com/0xdevelop/xjbBox/xjb_encryption"
)

func TestXJBEncryptionFunctions(t *testing.T) {
	pre_en_str := "fgfgfgh"
	en_key := "test"
	alen := len(pre_en_str)
	en_Str := xjb_encryption.XJBEncryptionGo(pre_en_str, en_key)

	fmt.Printf("en_str[%s]%d", en_Str, alen)

	de_str := xjb_encryption.XJBDecryptionGo(en_Str, en_key)
	b_len := len(de_str)
	fmt.Printf("en_str[%s]%d", de_str, b_len)

}

func TestXJBEnc(t *testing.T) {
	for i := 0; i < 2; i++ {
		pre_en_str := fmt.Sprintf("%d%s%d", i, "dsfsdf", i+1)
		en_key := "test"
		alen := len(pre_en_str)
		en_Str := xjb_encryption.XJBEnc(pre_en_str, en_key)

		fmt.Printf("en_str[%s]%d\n", en_Str, alen)

		de_str := xjb_encryption.XJBDec(en_Str, en_key)
		b_len := len(de_str)

		fmt.Printf("de_str[%s]%d\n", de_str, b_len)

		cd_str := xjb_encryption.XJBDecryptionGo(en_Str, en_key)
		cd_len := len(cd_str)
		fmt.Printf("en_str[%s]%d\n%s%d", de_str, b_len, cd_str, cd_len)
	}
}

func TestFatalFunc(t *testing.T) {
	for i := 0; i < 2; i++ {
		pre_en_str := fmt.Sprintf("%d%s%d", i, "dsfsdf", i+1)
		en_key := "test"
		alen := len(pre_en_str)
		en_Str := xjb_encryption.FatalEnc(pre_en_str, en_key)

		fmt.Printf("en_str[%s]%d\n", en_Str, alen)

		de_str := xjb_encryption.FatalDec(en_Str, en_key)
		b_len := len(de_str)

		fmt.Printf("de_str[%s]%d\n", de_str, b_len)

		cd_str := xjb_encryption.XJBDecryptionGo(en_Str, en_key)
		cd_len := len(cd_str)
		fmt.Printf("en_str[%s]%d\n%s%d", de_str, b_len, cd_str, cd_len)

		cf_str := xjb_encryption.XJBDec(en_Str, en_key)
		cf_len := len(cd_str)
		fmt.Printf("en_str[%s]%d\n%s%d\n%s%d", de_str, b_len, cd_str, cd_len, cf_str, cf_len)
	}
}

func TestPlusEncDec(t *testing.T) {
	for i := 0; i < 2; i++ {
		pre_en_str := fmt.Sprintf("%d%s%d", i, "dsfsdf", i+1)
		en_key := "test"
		alen := len(pre_en_str)
		en_Str := xjb_encryption.XJBEncPlus(pre_en_str, en_key)

		fmt.Printf("en_str[%s]%d\n", en_Str, alen)

		de_str := xjb_encryption.XJBDecPlus(en_Str, en_key)
		b_len := len(de_str)

		fmt.Printf("de_str[%s]%d\n", de_str, b_len)

	}
}

func TestGetEnLibVersion(t *testing.T) {
	avstion := xjb_encryption.GetEncryptionLibVersion()
	fmt.Printf("%s", avstion)
}
