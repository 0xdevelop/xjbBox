package xjb_api_async_task

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_async_task/xjb_api_async_task_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_async_task/xjb_api_async_task_model"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_database"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_error_code"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_methods_adapter"
	"github.com/0xdevelop/xjbBox/xjb_log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// 原始原因只进服务日志；任务记录会经 task.get 返回给调用方。
	messageInternal  = "internal service error"
	messageTimedOut  = "task lifecycle timed out"
	messageWriteback = "execution result writeback was incomplete; not rerun"
	messageRetryOver = "task execute retry limit reached"

	outcomeWriteAttempts = 3
	outcomeRetryDelay    = 200 * time.Millisecond
)

// inFlight 记录本进程正在执行的任务。认领事务提交前登记，结束后移除，恢复流程据此排除在途任务。
var (
	inFlightMutex sync.Mutex
	inFlight      = map[string]struct{}{}
)

func markInFlight(taskID string) {
	inFlightMutex.Lock()
	defer inFlightMutex.Unlock()
	inFlight[taskID] = struct{}{}
}

func unmarkInFlight(taskID string) {
	inFlightMutex.Lock()
	defer inFlightMutex.Unlock()
	delete(inFlight, taskID)
}

func isInFlight(taskID string) bool {
	inFlightMutex.Lock()
	defer inFlightMutex.Unlock()
	_, exists := inFlight[taskID]
	return exists
}

// XJBAPIAsyncTaskInfo 是执行期的任务身份。异步执行不依赖受理时的登录状态，业务从这里取属主。
type XJBAPIAsyncTaskInfo struct {
	TaskID         string
	UserID         *string
	ExecutionCount int
}

type taskInfoContextKey struct{}

// InfoFromContext 供异步 Execute 读取当前任务身份。
func InfoFromContext(ctx context.Context) (*XJBAPIAsyncTaskInfo, bool) {
	info, ok := ctx.Value(taskInfoContextKey{}).(*XJBAPIAsyncTaskInfo)
	return info, ok
}

// claimNext 原子认领一条排队任务，没有任务时返回 nil。
// SQLite 用一次 UPDATE ... RETURNING；MySQL 8.0+ 和 PostgreSQL 用 FOR UPDATE SKIP LOCKED。
func claimNext(ctx context.Context) (*xjb_api_async_task_model.XJBAPIAsyncTask, error) {
	db, err := xjb_api_database.GormDB(ctx)
	if err != nil {
		return nil, err
	}
	task := &xjb_api_async_task_model.XJBAPIAsyncTask{}
	claimed := false
	err = xjb_api_database.WriteTransaction(db, &xjb_api_async_task_model.XJBAPIAsyncTask{}, func(tx *gorm.DB) error {
		now := time.Now().UTC()
		updates := map[string]interface{}{
			"run_status":      RunStatusRunning,
			"started_at":      &now,
			"execution_count": gorm.Expr("execution_count + 1"),
		}
		if tx.Dialector.Name() == "sqlite" {
			candidate := tx.Model(&xjb_api_async_task_model.XJBAPIAsyncTask{}).Select("id").
				Where("run_status = ?", RunStatusQueued).Order("id ASC").Limit(1)
			result := tx.Model(task).Clauses(clause.Returning{}).
				Where("id = (?) AND run_status = ?", candidate, RunStatusQueued).Updates(updates)
			if result.Error != nil || result.RowsAffected == 0 {
				return result.Error
			}
		} else {
			findErr := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
				Where("run_status = ?", RunStatusQueued).Order("id ASC").Take(task).Error
			if errors.Is(findErr, gorm.ErrRecordNotFound) {
				return nil
			}
			if findErr != nil {
				return findErr
			}
			// 先取出轮次再更新，不依赖 GORM 是否把表达式结果写回结构体。
			attempt := task.ExecutionCount + 1
			if updateErr := tx.Model(task).Updates(updates).Error; updateErr != nil {
				return updateErr
			}
			task.ExecutionCount = attempt
		}
		markInFlight(task.TaskID)
		claimed = true
		return appendStep(tx, task.TaskID, task.ExecutionCount, engineStepClaimed, stepKindEngine, RunStatusRunning, "", now)
	})
	if err != nil {
		if claimed {
			unmarkInFlight(task.TaskID)
		}
		return nil, err
	}
	if !claimed {
		return nil, nil
	}
	return task, nil
}

// executeClaimed 执行一条已认领的任务并写入终态。
// ctx 只在停止服务的宽限期用尽后取消：此时未完成的任务保持 running，下次启动恢复重跑。
func executeClaimed(ctx context.Context, task *xjb_api_async_task_model.XJBAPIAsyncTask) {
	defer unmarkInFlight(task.TaskID)
	runCtx := ctx
	if timeout := xjb_api_async_task_config.CurrentTaskLifecycleTimeout(); timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithDeadline(ctx, task.CreatedAt.Add(timeout))
		defer cancel()
	}
	runCtx = context.WithValue(runCtx, taskInfoContextKey{}, &XJBAPIAsyncTaskInfo{
		TaskID: task.TaskID, UserID: task.UserID, ExecutionCount: task.ExecutionCount,
	})

	result, err := runMethod(runCtx, task)
	if err != nil && ctx.Err() != nil {
		xjb_log.LogWarnf("async task interrupted by shutdown, will be resumed: task_id=%s", task.TaskID)
		return
	}
	end := outcome{processStatus: ProcessStatusSuccess, resultPayload: result}
	if err != nil {
		end = outcome{processStatus: ProcessStatusSystemError, errorMessage: messageInternal}
		if businessErr, isBusiness := xjb_api_error_code.As(err); isBusiness {
			end = outcome{processStatus: ProcessStatusFailed, errorCode: businessErr.Code, errorMessage: businessErr.Message}
		} else if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			end.errorMessage = messageTimedOut
		} else {
			xjb_log.LogErrorf("async task failed: task_id=%s method=%s: %v", task.TaskID, task.Method, err)
		}
	}
	// 写终态不受执行期限和停止信号影响，否则已完成的结果会丢失并被重跑。
	// 业务已经执行完，数据库短暂不可用时多试几次，不轻易丢掉结果。
	for attempt := 1; attempt <= outcomeWriteAttempts; attempt++ {
		if err = writeOutcome(context.WithoutCancel(ctx), task, end); err == nil || errors.Is(err, ErrTaskNotActive) {
			break
		}
		time.Sleep(time.Duration(attempt) * outcomeRetryDelay)
	}
	if err != nil {
		xjb_log.LogErrorf("async task outcome not saved: task_id=%s: %v", task.TaskID, err)
	}
}

func runMethod(ctx context.Context, task *xjb_api_async_task_model.XJBAPIAsyncTask) (result string, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("panic: %v\n%s", recovered, debug.Stack())
		}
	}()
	if err = ctx.Err(); err != nil {
		return "", err
	}
	method, ok := xjb_api_methods_adapter.Method(task.Method)
	if !ok {
		return "", errors.New("async method is no longer registered")
	}
	var input map[string]interface{}
	if err = json.Unmarshal([]byte(task.InputPayload), &input); err != nil {
		return "", fmt.Errorf("decode task input: %w", err)
	}
	value, err := method.Execute(ctx, input)
	if err != nil {
		return "", err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("encode task result: %w", err)
	}
	return string(encoded), nil
}

// outcome 是任务的一种结局。
type outcome struct {
	processStatus string
	resultPayload string
	errorCode     int
	errorMessage  string
}

// writeOutcome 分两步写终态：先标记写回中，再写结局。
// 中间崩溃时恢复流程看到标记就不会重跑，避免已经产生的业务结果再执行一遍。
func writeOutcome(ctx context.Context, task *xjb_api_async_task_model.XJBAPIAsyncTask, end outcome) error {
	db, err := xjb_api_database.GormDB(ctx)
	if err != nil {
		return err
	}
	pending := db.Model(&xjb_api_async_task_model.XJBAPIAsyncTask{}).
		Where("task_id = ? AND run_status = ? AND execution_count = ?", task.TaskID, RunStatusRunning, task.ExecutionCount).
		Update("writeback_pending", true)
	if pending.Error != nil {
		return pending.Error
	}
	saved, err := finishWhere(db, task.TaskID, end, "run_status = ? AND execution_count = ?", RunStatusRunning, task.ExecutionCount)
	if err == nil && !saved {
		return ErrTaskNotActive
	}
	return err
}

// finishWhere 在一个事务里把满足条件的任务置为终态并追加 finished 步进；条件不满足返回 false。
func finishWhere(db *gorm.DB, taskID string, end outcome, condition string, args ...interface{}) (bool, error) {
	now := time.Now().UTC()
	message := truncateMessage(end.errorMessage)
	updates := map[string]interface{}{
		"run_status":        RunStatusDone,
		"process_status":    end.processStatus,
		"completed_at":      &now,
		"error_code":        end.errorCode,
		"error_message":     message,
		"writeback_pending": false,
	}
	if end.processStatus == ProcessStatusSuccess {
		updates["result_payload"] = end.resultPayload
		updates["progress"] = 100.0
	}
	finished := false
	err := xjb_api_database.WriteTransaction(db, &xjb_api_async_task_model.XJBAPIAsyncTask{}, func(tx *gorm.DB) error {
		result := tx.Model(&xjb_api_async_task_model.XJBAPIAsyncTask{}).
			Where("task_id = ?", taskID).Where(condition, args...).Updates(updates)
		if result.Error != nil || result.RowsAffected != 1 {
			return result.Error
		}
		finished = true
		var attempt int
		if err := tx.Model(&xjb_api_async_task_model.XJBAPIAsyncTask{}).
			Where("task_id = ?", taskID).Select("execution_count").Scan(&attempt).Error; err != nil {
			return err
		}
		return appendStep(tx, taskID, attempt, engineStepFinished, stepKindEngine, RunStatusDone, message, now)
	})
	return finished && err == nil, err
}

// recoverInterrupted 处理库中 running 但不在本进程执行的任务：写回中断、超时或重跑次数用尽的落终态，其余重新排队。
func recoverInterrupted(ctx context.Context) error {
	db, err := xjb_api_database.GormDB(ctx)
	if err != nil {
		return err
	}
	var running []xjb_api_async_task_model.XJBAPIAsyncTask
	if err = db.Omit("input_payload", "result_payload").Where("run_status = ?", RunStatusRunning).Find(&running).Error; err != nil {
		return err
	}
	timeout := xjb_api_async_task_config.CurrentTaskLifecycleTimeout()
	retryLimit, retryLimited := xjb_api_async_task_config.CurrentRetryLimit()
	for _, task := range running {
		// 查询之后才判断在途：登记先于认领提交，查到 running 的在途任务此刻要么仍在途，要么已写完终态。
		if isInFlight(task.TaskID) {
			continue
		}
		message := ""
		switch {
		case task.WritebackPending:
			message = messageWriteback
		case timeout > 0 && !time.Now().Before(task.CreatedAt.Add(timeout)):
			message = messageTimedOut
		case retryLimited && task.ExecutionCount > retryLimit:
			message = messageRetryOver
		}
		if message == "" {
			err = requeue(db, task)
		} else {
			_, err = finishWhere(db, task.TaskID, outcome{processStatus: ProcessStatusSystemError, errorMessage: message},
				"run_status = ? AND execution_count = ?", RunStatusRunning, task.ExecutionCount)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func requeue(db *gorm.DB, task xjb_api_async_task_model.XJBAPIAsyncTask) error {
	return xjb_api_database.WriteTransaction(db, &xjb_api_async_task_model.XJBAPIAsyncTask{}, func(tx *gorm.DB) error {
		result := tx.Model(&xjb_api_async_task_model.XJBAPIAsyncTask{}).
			Where("task_id = ? AND run_status = ? AND execution_count = ? AND writeback_pending = ?",
				task.TaskID, RunStatusRunning, task.ExecutionCount, false).
			Updates(map[string]interface{}{"run_status": RunStatusQueued, "started_at": nil})
		if result.Error != nil || result.RowsAffected != 1 {
			return result.Error
		}
		xjb_log.LogInfof("async task requeued after interruption: task_id=%s", task.TaskID)
		return appendStep(tx, task.TaskID, task.ExecutionCount, engineStepRequeued, stepKindEngine, RunStatusQueued,
			"interrupted task requeued", time.Now().UTC())
	})
}

// expireQueued 把超过整体期限仍在排队的任务落为超时。
func expireQueued(ctx context.Context) error {
	timeout := xjb_api_async_task_config.CurrentTaskLifecycleTimeout()
	if timeout <= 0 {
		return nil
	}
	db, err := xjb_api_database.GormDB(ctx)
	if err != nil {
		return err
	}
	var expired []string
	if err = db.Model(&xjb_api_async_task_model.XJBAPIAsyncTask{}).
		Where("run_status = ? AND created_at <= ?", RunStatusQueued, time.Now().UTC().Add(-timeout)).
		Pluck("task_id", &expired).Error; err != nil {
		return err
	}
	for _, taskID := range expired {
		if _, err = finishWhere(db, taskID, outcome{processStatus: ProcessStatusSystemError, errorMessage: messageTimedOut},
			"run_status = ?", RunStatusQueued); err != nil {
			return err
		}
	}
	return nil
}
