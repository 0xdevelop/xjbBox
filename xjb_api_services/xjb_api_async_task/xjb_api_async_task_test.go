package xjb_api_async_task

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_async_task/xjb_api_async_task_model"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_database"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// 中断恢复的分支决定任务会不会被重复执行，逐一固定。
func TestRecoverInterruptedDecidesByRecordState(t *testing.T) {
	for name, test := range map[string]struct {
		config      *XJBAPIAsyncTaskConfig
		change      map[string]interface{}
		inFlight    bool
		wantRun     string
		wantMessage string
	}{
		"plain interruption is requeued":      {wantRun: RunStatusQueued},
		"still running here is left alone":    {inFlight: true, wantRun: RunStatusRunning},
		"unfinished writeback is not rerun":   {change: map[string]interface{}{"writeback_pending": true}, wantRun: RunStatusDone, wantMessage: messageWriteback},
		"zero retries means no rerun":         {config: &XJBAPIAsyncTaskConfig{TaskExecuteRetryLimitEnabled: true}, wantRun: RunStatusDone, wantMessage: messageRetryOver},
		"one retry allows the first rerun":    {config: &XJBAPIAsyncTaskConfig{TaskExecuteRetryLimitEnabled: true, TaskExecuteRetryLimitCount: 1}, wantRun: RunStatusQueued},
		"disabled timeout ignores the age":    {config: &XJBAPIAsyncTaskConfig{TaskLifecycleTimeoutSeconds: 1}, change: map[string]interface{}{"created_at": time.Now().UTC().Add(-72 * time.Hour)}, wantRun: RunStatusQueued},
		"timeout counts from acceptance time": {config: &XJBAPIAsyncTaskConfig{TaskLifecycleTimeoutEnabled: true, TaskLifecycleTimeoutSeconds: 60}, change: map[string]interface{}{"created_at": time.Now().UTC().Add(-time.Hour)}, wantRun: RunStatusDone, wantMessage: messageTimedOut},
	} {
		t.Run(name, func(t *testing.T) {
			db := openTaskDB(t, test.config)
			if _, err := Accept(context.Background(), "host.job", nil); err != nil {
				t.Fatal(err)
			}
			task, err := claimNext(context.Background())
			if err != nil || task == nil {
				t.Fatalf("claim: %v %v", task, err)
			}
			t.Cleanup(func() { unmarkInFlight(task.TaskID) })
			if !test.inFlight {
				unmarkInFlight(task.TaskID)
			}
			if test.change != nil {
				if err = db.Model(&xjb_api_async_task_model.XJBAPIAsyncTask{}).Where("task_id = ?", task.TaskID).Updates(test.change).Error; err != nil {
					t.Fatal(err)
				}
			}
			if err = recoverInterrupted(context.Background()); err != nil {
				t.Fatal(err)
			}
			got := readTask(t, db, task.TaskID)
			if got.RunStatus != test.wantRun || got.ErrorMessage != test.wantMessage {
				t.Fatalf("run_status=%s message=%q, want %s %q", got.RunStatus, got.ErrorMessage, test.wantRun, test.wantMessage)
			}
		})
	}
}

func TestExpireQueuedUsesTheConfiguredLifetime(t *testing.T) {
	db := openTaskDB(t, &XJBAPIAsyncTaskConfig{TaskLifecycleTimeoutEnabled: true, TaskLifecycleTimeoutSeconds: 60})
	taskIDs := make([]string, 2)
	for index := range taskIDs {
		accepted, err := Accept(context.Background(), "host.job", nil)
		if err != nil {
			t.Fatal(err)
		}
		taskIDs[index] = accepted.(map[string]interface{})["task_id"].(string)
	}
	if err := db.Model(&xjb_api_async_task_model.XJBAPIAsyncTask{}).Where("task_id = ?", taskIDs[0]).
		Update("created_at", time.Now().UTC().Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	if err := expireQueued(context.Background()); err != nil {
		t.Fatal(err)
	}
	if old, fresh := readTask(t, db, taskIDs[0]), readTask(t, db, taskIDs[1]); old.ProcessStatus != ProcessStatusSystemError || fresh.RunStatus != RunStatusQueued {
		t.Fatalf("old=%s/%s fresh=%s", old.RunStatus, old.ProcessStatus, fresh.RunStatus)
	}
}

// 同步方法里误用异步上报要得到明确错误，不能 panic。
func TestReportingOutsideATaskReturnsAnError(t *testing.T) {
	if err := Current(context.Background()).UpdateProgress(context.Background(), 10, ""); err != ErrNotInAsyncTask {
		t.Fatalf("error = %v", err)
	}
}

// 旧轮次迟到的上报不能写进新轮次。
func TestReportsFromASupersededAttemptAreRejected(t *testing.T) {
	db := openTaskDB(t, nil)
	if _, err := Accept(context.Background(), "host.job", nil); err != nil {
		t.Fatal(err)
	}
	task, err := claimNext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	unmarkInFlight(task.TaskID)
	stale := &XJBAPIAsyncTaskHandle{TaskID: task.TaskID, ExecutionCount: 1}
	if err = stale.UpdateProgress(context.Background(), 10, "first attempt"); err != nil {
		t.Fatal(err)
	}
	if err = recoverInterrupted(context.Background()); err != nil {
		t.Fatal(err)
	}
	if task, err = claimNext(context.Background()); err != nil || task.ExecutionCount != 2 {
		t.Fatalf("second claim: %+v %v", task, err)
	}
	t.Cleanup(func() { unmarkInFlight(task.TaskID) })
	if err = stale.UpdateProgress(context.Background(), 90, "late"); err != ErrTaskNotActive {
		t.Fatalf("late report returned %v", err)
	}
	if got := readTask(t, db, task.TaskID); got.Progress != 10 {
		t.Fatalf("late report changed progress to %v", got.Progress)
	}
}

func openTaskDB(t *testing.T, config *XJBAPIAsyncTaskConfig) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "task.db")+"?_journal_mode=WAL"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(Models()...); err != nil {
		t.Fatal(err)
	}
	if err = xjb_api_database.Set(db); err != nil {
		t.Fatal(err)
	}
	if err = Setup(config); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		Reset()
		xjb_api_database.Clear()
		_ = sqlDB.Close()
	})
	return db
}

func readTask(t *testing.T, db *gorm.DB, taskID string) *xjb_api_async_task_model.XJBAPIAsyncTask {
	t.Helper()
	task := &xjb_api_async_task_model.XJBAPIAsyncTask{}
	if err := db.Where("task_id = ?", taskID).Take(task).Error; err != nil {
		t.Fatal(err)
	}
	return task
}
