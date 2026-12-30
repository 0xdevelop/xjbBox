// Package xjb_api_async_task 受理异步调用：写入排队记录并返回 task_id。
// 本包不启动 Worker，也不读取鉴权上下文。调用方传入数据库、属主、方法和参数。
package xjb_api_async_task

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_async_task/xjb_api_async_task_model"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	RunStatusQueued = "queued"

	stepKindEngine     = "engine"
	engineStepAccepted = "accepted"
)

// ErrInvalidArguments 表示参数无法编码为 JSON。
var ErrInvalidArguments = errors.New("invalid async task arguments")

// Accept 把 methodName 和 arguments 写入排队区并返回 task_id。
// userID 为空表示没有属主。db 必须是已打开的主库。
func Accept(db *gorm.DB, userID *string, methodName string, arguments interface{}) (interface{}, error) {
	if db == nil {
		return nil, errors.New("relational storage is not initialized")
	}
	if methodName == "" {
		return nil, errors.New("async task method is required")
	}
	inputJSON, err := json.Marshal(arguments)
	if err != nil {
		return nil, ErrInvalidArguments
	}
	now := time.Now().UTC()
	task := &xjb_api_async_task_model.AsyncTask{
		Model:        gorm.Model{CreatedAt: now, UpdatedAt: now},
		TaskID:       uuid.NewString(),
		UserID:       userID,
		Method:       methodName,
		RunStatus:    RunStatusQueued,
		InputPayload: string(inputJSON),
	}
	if err = db.Transaction(func(tx *gorm.DB) error {
		if createErr := tx.Create(task).Error; createErr != nil {
			return createErr
		}
		return appendAcceptedStep(tx, task.TaskID, now)
	}); err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"task_id":    task.TaskID,
		"run_status": task.RunStatus,
	}, nil
}

func appendAcceptedStep(tx *gorm.DB, taskID string, now time.Time) error {
	row := &xjb_api_async_task_model.AsyncTaskStep{
		Model:            gorm.Model{CreatedAt: now, UpdatedAt: now},
		TaskID:           taskID,
		StepSeq:          1,
		Attempt:          0,
		Step:             engineStepAccepted,
		StepKind:         stepKindEngine,
		RunStatus:        RunStatusQueued,
		BusinessStatuses: "[]",
		Message:          "",
		StartedAt:        now,
	}
	return tx.Create(row).Error
}
