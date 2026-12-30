package xjb_api_async_task

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_async_task/xjb_api_async_task_model"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_database"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_method"
	"gorm.io/gorm"
)

// 步进来源：engine 由调度写入，business 由业务 Execute 上报。
const (
	stepKindEngine   = "engine"
	stepKindBusiness = "business"

	engineStepAccepted = "accepted"
	engineStepClaimed  = "claimed"
	engineStepRequeued = "requeued"
	engineStepFinished = "finished"

	// 与 message、error_message、progress_message 列宽一致。
	messageMaxBytes = 512
)

var (
	ErrNotInAsyncTask     = errors.New("not running inside an async task")
	ErrStepNotDeclared    = errors.New("step is not declared by this method")
	ErrStatusNotDeclared  = errors.New("status is not declared by the current step")
	ErrNoOpenBusinessStep = errors.New("no open business step in the current attempt")
)

// XJBAPIAsyncTaskHandle 是正在执行的异步任务，供 Execute 上报进度和阶段。
// 不在异步任务里时 Current 返回 nil，此时调用它的方法返回 ErrNotInAsyncTask，不会 panic。
type XJBAPIAsyncTaskHandle struct {
	TaskID string
	// ExecutionCount 从 1 开始，大于 1 说明上一轮被中断，本次是重跑。
	ExecutionCount int

	method *xjb_api_method.XJBAPIMethod
}

type taskContextKey struct{}

// Current 返回正在执行的异步任务，不在异步任务里时返回 nil。
func Current(ctx context.Context) *XJBAPIAsyncTaskHandle {
	task, _ := ctx.Value(taskContextKey{}).(*XJBAPIAsyncTaskHandle)
	return task
}

// UpdateProgress 上报 0 到 100 的进度。
func (task *XJBAPIAsyncTaskHandle) UpdateProgress(ctx context.Context, progress float64, message string) error {
	if !(progress >= 0 && progress <= 100) {
		return errors.New("invalid task progress")
	}
	return task.report(ctx, func(tx *gorm.DB, _ time.Time) error {
		return tx.Model(&xjb_api_async_task_model.XJBAPIAsyncTask{}).Where("task_id = ?", task.TaskID).
			Updates(map[string]interface{}{"progress": progress, "progress_message": truncateMessage(message)}).Error
	})
}

// BeginStep 进入方法声明过的一个业务阶段，上一个阶段随之关闭。
func (task *XJBAPIAsyncTaskHandle) BeginStep(ctx context.Context, step string, message string) error {
	return task.report(ctx, func(tx *gorm.DB, now time.Time) error {
		if _, declared := task.method.Step(step); !declared {
			return ErrStepNotDeclared
		}
		return appendStep(tx, task.TaskID, task.ExecutionCount, step, stepKindBusiness, RunStatusRunning, message, now)
	})
}

// ReportStatus 给当前阶段追加一个声明过的业务状态，重复上报只保留一次；message 覆盖阶段说明。
func (task *XJBAPIAsyncTaskHandle) ReportStatus(ctx context.Context, status string, message string) error {
	return task.report(ctx, func(tx *gorm.DB, now time.Time) error {
		current := &xjb_api_async_task_model.XJBAPIAsyncTaskStep{}
		if err := tx.Where("task_id = ?", task.TaskID).Order("step_seq DESC").Take(current).Error; err != nil {
			return err
		}
		if current.StepKind != stepKindBusiness || current.Attempt != task.ExecutionCount || current.CompletedAt != nil {
			return ErrNoOpenBusinessStep
		}
		if step, _ := task.method.Step(current.Step); !slices.Contains(step.Statuses, status) {
			return ErrStatusNotDeclared
		}
		statuses, err := decodeStatuses(current.BusinessStatuses)
		if err != nil {
			return err
		}
		if !slices.Contains(statuses, status) {
			statuses = append(statuses, status)
		}
		encoded, err := json.Marshal(statuses)
		if err != nil {
			return err
		}
		return tx.Model(current).Updates(map[string]interface{}{
			"business_statuses": string(encoded),
			"updated_at":        now,
			"message":           truncateMessage(message),
		}).Error
	})
}

// report 锁住当前轮次的任务行再写入。任务已结束或已进入新轮次时返回 ErrTaskNotActive。
func (task *XJBAPIAsyncTaskHandle) report(ctx context.Context, write func(tx *gorm.DB, now time.Time) error) error {
	if task == nil {
		return ErrNotInAsyncTask
	}
	db, err := xjb_api_database.GormDB(ctx)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	return xjb_api_database.WriteTransaction(db, &xjb_api_async_task_model.XJBAPIAsyncTask{}, func(tx *gorm.DB) error {
		// 先更新一次锁住任务行，再确认轮次。不看 RowsAffected：
		// MySQL 在值没有变化时返回 0，同一毫秒内的两次上报会被误判为任务已结束。
		current := func() *gorm.DB {
			return tx.Model(&xjb_api_async_task_model.XJBAPIAsyncTask{}).
				Where("task_id = ? AND run_status = ? AND execution_count = ?", task.TaskID, RunStatusRunning, task.ExecutionCount)
		}
		if err := current().Update("updated_at", now).Error; err != nil {
			return err
		}
		var active int64
		if err := current().Count(&active).Error; err != nil {
			return err
		}
		if active != 1 {
			return ErrTaskNotActive
		}
		return write(tx, now)
	})
}

// appendStep 关闭任务当前开放的阶段并追加新阶段。调用方必须已在同一事务内写过任务行，借行锁保证序号连续。
func appendStep(tx *gorm.DB, taskID string, attempt int, step string, kind string, runStatus string, message string, now time.Time) error {
	if err := tx.Model(&xjb_api_async_task_model.XJBAPIAsyncTaskStep{}).
		Where("task_id = ? AND completed_at IS NULL", taskID).
		Updates(map[string]interface{}{"completed_at": &now, "updated_at": now}).Error; err != nil {
		return err
	}
	var lastSeq int
	if err := tx.Model(&xjb_api_async_task_model.XJBAPIAsyncTaskStep{}).
		Where("task_id = ?", taskID).Select("COALESCE(MAX(step_seq), 0)").Scan(&lastSeq).Error; err != nil {
		return err
	}
	row := &xjb_api_async_task_model.XJBAPIAsyncTaskStep{
		Model:            gorm.Model{CreatedAt: now, UpdatedAt: now},
		TaskID:           taskID,
		StepSeq:          lastSeq + 1,
		Attempt:          attempt,
		Step:             step,
		StepKind:         kind,
		RunStatus:        runStatus,
		BusinessStatuses: "[]",
		Message:          truncateMessage(message),
		StartedAt:        now,
	}
	if runStatus == RunStatusDone {
		row.CompletedAt = &now
	}
	return tx.Create(row).Error
}

func loadSteps(tx *gorm.DB, taskID string) ([]map[string]interface{}, error) {
	var rows []*xjb_api_async_task_model.XJBAPIAsyncTaskStep
	if err := tx.Where("task_id = ?", taskID).Order("step_seq ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	steps := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		statuses, err := decodeStatuses(row.BusinessStatuses)
		if err != nil {
			return nil, err
		}
		step := map[string]interface{}{
			"step_seq":          row.StepSeq,
			"attempt":           row.Attempt,
			"step":              row.Step,
			"step_kind":         row.StepKind,
			"run_status":        row.RunStatus,
			"business_statuses": statuses,
			"message":           row.Message,
			"started_at":        row.StartedAt.UTC().Format(time.RFC3339Nano),
			"updated_at":        row.UpdatedAt.UTC().Format(time.RFC3339Nano),
			"completed_at":      nil,
		}
		if row.CompletedAt != nil {
			step["completed_at"] = row.CompletedAt.UTC().Format(time.RFC3339Nano)
		}
		steps = append(steps, step)
	}
	return steps, nil
}

func decodeStatuses(raw string) ([]string, error) {
	statuses := make([]string, 0)
	if raw == "" {
		return statuses, nil
	}
	err := json.Unmarshal([]byte(raw), &statuses)
	return statuses, err
}

// truncateMessage 按 UTF-8 字符边界截断到列宽，超长说明不能让终态写入失败。
func truncateMessage(message string) string {
	if len(message) <= messageMaxBytes {
		return message
	}
	cut := messageMaxBytes
	for cut > 0 && !utf8.RuneStart(message[cut]) {
		cut--
	}
	return message[:cut]
}
