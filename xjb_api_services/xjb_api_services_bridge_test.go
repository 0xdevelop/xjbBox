package xjb_api_services

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// 只引用入口包就能完成 bridge 接入：读取外部身份、异步任务归属、登出吊销。
func TestBridgeIdentityWorksThroughTheEntryPackage(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "idp.pem")
	if err = os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	const subject = "idp|a-subject-longer-than-thirty-six-characters"
	sign := func(issuedAt time.Time) string {
		token, signErr := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
			"sub": subject, "iat": issuedAt.Unix(), "exp": time.Now().Add(time.Hour).Unix(),
		}).SignedString(key)
		if signErr != nil {
			t.Fatal(signErr)
		}
		return token
	}

	db, port := openSDKTestDB(t), freePorts(t, 1)[0]
	whoami := asyncMethod("host.whoami", func(ctx context.Context, _ map[string]interface{}) (interface{}, error) {
		caller, callerErr := Caller(ctx)
		if callerErr != nil {
			return nil, callerErr
		}
		return map[string]interface{}{"sub": caller.BridgeClaims.UserID, "source": caller.AuthSource}, nil
	})
	whoami.Async = false
	logout := asyncMethod("auth.logout", func(ctx context.Context, _ map[string]interface{}) (interface{}, error) {
		caller, callerErr := Caller(ctx)
		if callerErr != nil {
			return nil, callerErr
		}
		return map[string]interface{}{"logged_out": true}, RevokeBridgeUser(ctx, caller.UserID)
	})
	logout.Async = false
	job := asyncMethod("host.job", func(ctx context.Context, _ map[string]interface{}) (interface{}, error) {
		caller, callerErr := Caller(ctx)
		if callerErr != nil {
			return nil, callerErr
		}
		return map[string]interface{}{"owner": caller.UserID}, nil
	})
	options := asyncOptions(db, port, whoami, logout, job)
	options.Auth = &XJBAPIAuthConfig{AuthType: AuthTypeBridge, Bridge: &XJBAPIAuthConfigBridge{PublicKeyPath: keyPath, RevocationStore: NewMemoryRevocationStore()}}
	startAsync(t, options)

	// 用户和令牌归外部 IdP，本地不建账户表，也不开放本地注册登录。
	assertTables(t, db, "async_task_steps", "async_tasks")
	if content, ok := call(t, port, "", "auth.register", nil); ok || content["error_code"] != 10001.0 {
		t.Fatalf("local account method is exposed in bridge mode: %v", content)
	}

	token := sign(time.Now().Add(-time.Minute))
	if got := callOK(t, port, token, "host.whoami", nil); got["sub"] != subject || got["source"] != AuthSourceBridge {
		t.Fatalf("whoami = %v", got)
	}
	task := waitTask(t, port, token, callOK(t, port, token, "host.job", nil)["task_id"].(string))
	if owner := task["result"].(map[string]interface{})["owner"]; owner != subject {
		t.Fatalf("task owner = %v", owner)
	}
	callOK(t, port, token, "auth.logout", nil)
	if content, ok := call(t, port, token, "host.whoami", nil); ok || content["error_code"] != 10004.0 {
		t.Fatalf("token issued before logout still works: %v", content)
	}
	callOK(t, port, sign(time.Now().Add(2*time.Second)), "host.whoami", nil)

	StopAPIServices()
	options.Auth.Bridge.RevocationStore = nil
	startAsync(t, options)
	if RevokeBridgeUser(context.Background(), subject) == nil {
		t.Fatal("revocation without a store was reported as success")
	}
}
