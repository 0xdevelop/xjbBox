package xjb_api_executer

import (
	"testing"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_config"
	"github.com/0xdevelop/xjbBox/xjb_encryption"
)

func TestNormalizePlainArguments(t *testing.T) {
	xjb_api_config.CurrentApiCfg = &xjb_api_config.XJBAPIConfig{}

	arguments := map[string]interface{}{
		"username": "test",
	}
	params, err := normalizeArguments(arguments, "")
	if err != nil {
		t.Fatalf("normalize arguments: %v", err)
	}
	if params["username"] != "test" {
		t.Fatalf("unexpected params: %#v", params)
	}
}

func TestNormalizeEncryptedArguments(t *testing.T) {
	xjb_api_config.CurrentApiCfg = &xjb_api_config.XJBAPIConfig{
		NeedEncryption: true,
	}
	encryptionKey := "test-client/1753421234567A9K2"
	encrypted := xjb_encryption.XJBEnc(
		`{"username":"test","password":"123456"}`,
		encryptionKey,
	)

	params, err := normalizeArguments(encrypted, encryptionKey)
	if err != nil {
		t.Fatalf("normalize encrypted arguments: %v", err)
	}
	if params["username"] != "test" || params["password"] != "123456" {
		t.Fatalf("unexpected params: %#v", params)
	}
}
