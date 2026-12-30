package xjb_api_async_task

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_async_task/xjb_api_async_task_model"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_database"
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
	messageMaxBytes     = 512
	maxBusinessStatuses = 32
)

var (
	ErrStepNoTaskContext            = errors.New("step report requires async task execute context")
	ErrStepNotRegistered            = errors.New("step is not registered for this task method")
	ErrStepBusinessStatusNotAllowed = errors.New("business status is not registered for the current step")
	ErrNoOpenBusinessStep           = errors.New("no open business step in the current attempt")

	stepNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
)

// XJBAPIAsyncTaskStepSpec 是业务为异步方法注册的一个阶段，以及该阶段允许上报的业务状态。
type XJBAPIAsyncTaskStepSpec struct {
	Step             string
	BusinessStatuses []string
}

var (
	businessStepsMutex sync.RWMutex
	businessSteps      = map[string]map[string][]string{}
)

// RegisterBusinessSteps 注册一个异步方法的业务阶段。名字非法、与引擎阶段重名或重复时返回错误。
// 再次注册会替换该方法原有的定义。
func RegisterBusinessSteps(method string, specs ...XJBAPIAsyncTaskStepSpec) error {
	if method == "" || len(specs) == 0 {
		return errors.New("business steps require a method name and at least one step")
	}
	steps := make(map[string][]string, len(specs))
	for _, spec := range specs {
		switch spec.Step {
		case engineStepAccepted, engineStepClaimed, engineStepRequeued, engineStepFinished:
			return fmt.Errorf("%s: %s is reserved for the engine", method, spec.Step)
		}
		if _, duplicate := steps[spec.Step]; duplicate || !stepNamePattern.MatchString(spec.Step) {
			return fmt.Errorf("%s: invalid or duplicate business step %q", method, spec.Step)
		}
		if len(spec.BusinessStatuses) > maxBusinessStatuses {
			return fmt.Errorf("%s/%s: at most %d business statuses per step", method, spec.Step, maxBusinessStatuses)
		}
		for index, status := range spec.BusinessStatuses {
			if !stepNamePattern.MatchString(status) || slices.Contains(spec.BusinessStatuses[:index], status) {
				return fmt.Errorf("%s/%s: invalid or duplicate business status %q", method, spec.Step, status)
			}
		}
		steps[spec.Step] = slices.Clone(spec.BusinessStatuses)
	}
	businessStepsMutex.Lock()
	defer businessStepsMutex.Unlock()
	businessSteps[method] = steps
	return nil
}

func registeredStatuses(method string, step string) ([]string, bool) {
	businessStepsMutex.RLock()
	defer businessStepsMutex.RUnlock()
	statuses, ok := businessSteps[method][step]
	return statuses, ok
}

// BeginStep 供异步 Execute 开启一个已注册的业务阶段，上一个阶段随之关闭。
func BeginStep(ctx context.Context, step string, message string) error {
	return reportRunning(ctx, func(tx *gorm.DB, info *XJBAPIAsyncTaskInfo, method string, now time.Time) error {
		if _, registered := registeredStatuses(method, step); !registered {
			return ErrStepNotRegistered
		}
		return appendStep(tx, info.TaskID, info.ExecutionCount, step, stepKindBusiness, RunStatusRunning, message, now)
	})
}

// ReportStepBusinessStatus 向当前业务阶段追加一个已注册的业务状态，重复状态只保留一次；message 覆盖阶段说明。
func ReportStepBusinessStatus(ctx context.Context, businessStatus string, message string) error {
	return reportRunning(ctx, func(tx *gorm.DB, info *XJBAPIAsyncTaskInfo, method string, now time.Time) error {
		current := &xjb_api_async_task_model.XJBAPIAsyncTaskStep{}
		err := tx.Where("task_id = ?", info.TaskID).Order("step_seq DESC").Take(current).Error
		if err != nil {
			return err
		}
		if current.StepKind != stepKindBusiness || current.Attempt != info.ExecutionCount || current.CompletedAt != nil {
			return ErrNoOpenBusinessStep
		}
		allowed, registered := registeredStatuses(method, current.Step)
		if !registered {
			return ErrStepNotRegistered
		}
		if !slices.Contains(allowed, businessStatus) {
			return ErrStepBusinessStatusNotAllowed
		}
		statuses, err := decodeStatuses(current.BusinessStatuses)
		if err != nil {
			return err
		}
		if !slices.Contains(statuses, businessStatus) {
			statuses = append(statuses, businessStatus)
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

// UpdateProgress 供异步 Execute 上报 0 到 100 的进度。
func UpdateProgress(ctx context.Context, progress float64, message string) error {
	if !(progress >= 0 && progress <= 100) {
		return errors.New("invalid task progress")
	}
	return reportRunning(ctx, func(tx *gorm.DB, info *XJBAPIAsyncTaskInfo, _ string, _ time.Time) error {
		return tx.Model(&xjb_api_async_task_model.XJBAPIAsyncTask{}).Where("task_id = ?", info.TaskID).
			Updates(map[string]interface{}{"progress": progress, "progress_message": truncateMessage(message)}).Error
	})
}

// reportRunning 锁住当前轮次的任务行再写入上报。任务已结束或已进入新轮次时返回 ErrTaskNotActive。
func reportRunning(ctx context.Context, report func(*gorm.DB, *XJBAPIAsyncTaskInfo, string, time.Time) error) error {
	info, ok := InfoFromContext(ctx)
	if !ok {
		return ErrStepNoTaskContext
	}
	db, err := xjb_api_database.GormDB(ctx)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	return xjb_api_database.WriteTransaction(db, &xjb_api_async_task_model.XJBAPIAsyncTask{}, func(tx *gorm.DB) error {
		// 先更新一次锁住任务行，再读状态。不看 RowsAffected：MySQL 在值没有变化时返回 0，同一毫秒内的两次上报会被误判为任务已结束。
		current := func() *gorm.DB {
			return tx.Model(&xjb_api_async_task_model.XJBAPIAsyncTask{}).
				Where("task_id = ? AND run_status = ? AND execution_count = ?", info.TaskID, RunStatusRunning, info.ExecutionCount)
		}
		if err := current().Update("updated_at", now).Error; err != nil {
			return err
		}
		var methods []string
		if err := current().Pluck("method", &methods).Error; err != nil {
			return err
		}
		if len(methods) != 1 {
			return ErrTaskNotActive
		}
		return report(tx, info, methods[0], now)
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
