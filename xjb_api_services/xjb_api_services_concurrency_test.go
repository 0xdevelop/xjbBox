package xjb_api_services

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_common"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

// 指向一个可随意清空的空库，例如 root:pwd@tcp(127.0.0.1:3306)/xjb_test?parseTime=true。不设则只测 SQLite。
const testMysqlDSNEnv = "XJB_API_TEST_MYSQL_DSN"

// 不同用户同时注册、登录、刷新、取验证码和提交异步任务，不能因为数据库锁冲突而失败。
func TestConcurrentUsersDoNotFailOnDatabaseLocks(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) { runConcurrentUsers(t, openSDKTestDB(t)) })
	t.Run("mysql", func(t *testing.T) {
		dsn := os.Getenv(testMysqlDSNEnv)
		if dsn == "" {
			t.Skip(testMysqlDSNEnv + " is not set")
		}
		db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if sqlDB, dbErr := db.DB(); dbErr == nil {
				_ = sqlDB.Close()
			}
		})
		runConcurrentUsers(t, db)
	})
}

func runConcurrentUsers(t *testing.T, db *gorm.DB) {
	const users, jobs = 24, 4
	const hashSecret = "sdk-test-verification-hash-secret-value"
	port, interval := freePorts(t, 1)[0], 60
	options := asyncOptions(db, port, asyncMethod("host.job", func(ctx context.Context, _ map[string]interface{}) (interface{}, error) {
		return "ok", AsyncTask(ctx).UpdateProgress(ctx, 50, "half")
	}))
	options.Auth.Verification = &XJBAPIAuthConfigVerification{
		CodeTTLSeconds: 600, MaxAttempts: 3, SendIntervalSeconds: &interval, HourlySendLimit: 5, CodeHashSecret: hashSecret,
	}
	startAsync(t, options)

	run := fmt.Sprint(time.Now().UnixNano())
	var group sync.WaitGroup
	for index := range users {
		email := fmt.Sprintf("user%d.%s@example.com", index, run)
		now := time.Now().UTC()
		if err := db.Table("auth_verify_codes").Create(map[string]interface{}{
			"recipient": email, "code_hash": xjb_api_auth_common.VerificationCodeHash(hashSecret, email, "123456"),
			"attempts_remaining": 3, "expires_at": now.Add(time.Hour), "resend_available_at": now,
			"send_window_started_at": now, "send_count": 1, "sent_at": now, "created_at": now, "updated_at": now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		group.Add(1)
		go func() {
			defer group.Done()
			request := func(token string, name string, arguments string) string {
				_, payload := postJSON(t, port, map[string]string{"Authorization": "Bearer " + token},
					`{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"`+name+`","arguments":`+arguments+`}}`)
				if !strings.Contains(payload, `"isError":false`) {
					t.Errorf("%s failed: %s", name, payload)
				}
				return payload
			}
			field := func(payload string, name string) string {
				_, rest, _ := strings.Cut(payload, `\"`+name+`\":\"`)
				value, _, _ := strings.Cut(rest, `\"`)
				return value
			}
			request("", "auth.register", fmt.Sprintf(`{"user_name":"u%d_%s","email":"%s","password":"%s","verify_code":"123456"}`, index, run[:12], email, asyncTestPassword))
			session := request("", "auth.login.email", fmt.Sprintf(`{"login_method":"password","email":"%s","password":"%s"}`, email, asyncTestPassword))
			session = request("", "auth.jwt_token.refresh", `{"refresh_token":"`+field(session, "refresh_token")+`"}`)
			request("", "auth.verify_code.send.email", `{"email":"new.`+email+`"}`)
			for range jobs {
				request(field(session, "jwt_token"), "host.job", `{}`)
			}
		}()
	}
	group.Wait()
	if t.Failed() {
		return
	}
	var succeeded int64
	for deadline := time.Now().Add(15 * time.Second); succeeded < users*jobs && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if err := db.Table("async_tasks").Where("process_status = ? AND execution_count = 1", "success").Count(&succeeded).Error; err != nil {
			t.Fatal(err)
		}
	}
	if succeeded < users*jobs {
		t.Fatalf("succeeded = %d, want %d", succeeded, users*jobs)
	}
}
