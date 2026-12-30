// Package xjb_api_async_task 是异步任务域：受理、执行、中断恢复和查询。
// 主库里的任务记录是唯一真相源，请求连接断开不影响已受理的任务。
// Execute 必须幂等或自行查重：进程中断后，执行到一半的任务会重跑。
package xjb_api_async_task

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_async_task/xjb_api_async_task_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_async_task/xjb_api_async_task_model"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_common"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_session"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_database"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_error_code"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_methods_adapter"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type XJBAPIAsyncTaskConfig = xjb_api_async_task_config.XJBAPIAsyncTaskConfig

// 程序级运行状态。done 是唯一终态。
const (
	RunStatusQueued  = "queued"
	RunStatusRunning = "running"
	RunStatusDone    = "done"
)

// 业务级处理结局。进行中为空，done 时必有值。
const (
	ProcessStatusSuccess     = "success"
	ProcessStatusFailed      = "failed"
	ProcessStatusCancelled   = "cancelled"
	ProcessStatusSystemError = "system_error"
)

const (
	MethodTaskGet    = "task.get"
	MethodTaskList   = "task.list"
	MethodTaskCancel = "task.cancel"

	taskListLimit = 50
)

var (
	// ErrInvalidArguments 表示参数无法编码为 JSON。
	ErrInvalidArguments = errors.New("invalid async task arguments")
	// ErrTaskNotActive 表示任务已结束，或上报来自已经被取代的旧轮次。
	ErrTaskNotActive = errors.New("task is not active")
)

// Setup 校验并启用调度配置，传 nil 使用缺省值。
func Setup(config *XJBAPIAsyncTaskConfig) error {
	if err := config.Validate(); err != nil {
		return err
	}
	xjb_api_async_task_config.CurrentCfgAsyncTask = config
	return nil
}

// Reset 清掉当前调度配置。
func Reset() {
	xjb_api_async_task_config.CurrentCfgAsyncTask = nil
}

// Models 返回本域需要迁移的库表模型。
func Models() []interface{} {
	return []interface{}{
		&xjb_api_async_task_model.XJBAPIAsyncTask{},
		&xjb_api_async_task_model.XJBAPIAsyncTaskStep{},
	}
}

func LoadAPIMethods() {
	taskIDSchema := func() map[string]interface{} {
		return xjb_api_auth_common.InputSchema(
			map[string]interface{}{"task_id": xjb_api_auth_common.StringSchema("uuid", 36, 36)},
			"task_id",
		)
	}
	xjb_api_methods_adapter.AddMethod(&xjb_api_methods_adapter.XJBAPIMethod{
		Name:          MethodTaskGet,
		Description:   "查询我的异步任务状态、步进和结果",
		APIKeyAllowed: true,
		InputSchema:   taskIDSchema(),
		Execute:       TaskGet,
	})
	xjb_api_methods_adapter.AddMethod(&xjb_api_methods_adapter.XJBAPIMethod{
		Name:          MethodTaskList,
		Description:   "列出我的异步任务，新的在前，最多 50 条",
		APIKeyAllowed: true,
		InputSchema:   xjb_api_auth_common.InputSchema(map[string]interface{}{}),
		Execute:       TaskList,
	})
	xjb_api_methods_adapter.AddMethod(&xjb_api_methods_adapter.XJBAPIMethod{
		Name:          MethodTaskCancel,
		Description:   "取消我的排队中任务；执行中的任务不能取消",
		APIKeyAllowed: true,
		InputSchema:   taskIDSchema(),
		Execute:       TaskCancel,
	})
}

// Accept 把一次调用写入排队区并返回 task_id，随后唤醒调度。userID 为空表示没有属主，这类任务查不到也不能取消。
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
	task := &xjb_api_async_task_model.XJBAPIAsyncTask{
		Model:        gorm.Model{CreatedAt: now, UpdatedAt: now},
		TaskID:       uuid.NewString(),
		UserID:       userID,
		Method:       methodName,
		RunStatus:    RunStatusQueued,
		InputPayload: string(inputJSON),
	}
	if err = xjb_api_database.WriteTransaction(db, &xjb_api_async_task_model.XJBAPIAsyncTask{}, func(tx *gorm.DB) error {
		if createErr := tx.Create(task).Error; createErr != nil {
			return createErr
		}
		return appendStep(tx, task.TaskID, 0, engineStepAccepted, stepKindEngine, RunStatusQueued, "", now)
	}); err != nil {
		return nil, err
	}
	wakeDispatcher()
	return map[string]interface{}{
		"task_id":    task.TaskID,
		"run_status": task.RunStatus,
	}, nil
}

// taskRequest 取出 task_id 参数、调用方标识和数据库句柄。
func taskRequest(ctx context.Context, input interface{}) (taskID string, ownerID string, db *gorm.DB, err error) {
	params, ok := xjb_api_auth_common.InputObject(input)
	if !ok || !xjb_api_auth_common.HasOnlyKeys(params, "task_id") {
		return "", "", nil, xjb_api_error_code.ErrInvalidArguments
	}
	taskID, ok = xjb_api_auth_common.RequiredString(params, "task_id")
	if !ok || uuid.Validate(taskID) != nil {
		return "", "", nil, xjb_api_error_code.ErrInvalidArguments
	}
	if ownerID, err = xjb_api_auth_session.AuthenticatedOwnerID(ctx); err != nil {
		return "", "", nil, err
	}
	db, err = xjb_api_database.GormDB(ctx)
	return taskID, ownerID, db, err
}

// TaskGet 返回任务和全部步进。不存在与非本人统一返回参数错误，不泄露任务是否存在。
func TaskGet(ctx context.Context, input interface{}) (interface{}, error) {
	taskID, ownerID, db, err := taskRequest(ctx, input)
	if err != nil {
		return nil, err
	}
	task := &xjb_api_async_task_model.XJBAPIAsyncTask{}
	var steps []map[string]interface{}
	// 任务行和步进在同一个只读快照里取，避免状态与步进对不上。
	err = db.Transaction(func(tx *gorm.DB) error {
		if findErr := tx.Where("task_id = ? AND user_id = ?", taskID, ownerID).Take(task).Error; findErr != nil {
			return findErr
		}
		var stepErr error
		steps, stepErr = loadSteps(tx, taskID)
		return stepErr
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, xjb_api_error_code.ErrInvalidArguments
	}
	if err != nil {
		return nil, err
	}

	item := taskView(task)
	if task.ProcessStatus == ProcessStatusSuccess && task.ResultPayload != "" {
		item["result"] = json.RawMessage(task.ResultPayload)
	}
	item["execution_count"] = task.ExecutionCount
	item["steps"] = steps
	item["current_step"] = nil
	item["current_business_step"] = nil
	if len(steps) > 0 {
		item["current_step"] = steps[len(steps)-1]
	}
	for index := len(steps) - 1; index >= 0; index-- {
		if steps[index]["step_kind"] == stepKindBusiness && steps[index]["attempt"] == task.ExecutionCount {
			item["current_business_step"] = steps[index]
			break
		}
	}
	return map[string]interface{}{"task": item}, nil
}

func TaskList(ctx context.Context, input interface{}) (interface{}, error) {
	params, ok := xjb_api_auth_common.InputObject(input)
	if !ok || !xjb_api_auth_common.HasOnlyKeys(params) {
		return nil, xjb_api_error_code.ErrInvalidArguments
	}
	ownerID, err := xjb_api_auth_session.AuthenticatedOwnerID(ctx)
	if err != nil {
		return nil, err
	}
	db, err := xjb_api_database.GormDB(ctx)
	if err != nil {
		return nil, err
	}
	var tasks []*xjb_api_async_task_model.XJBAPIAsyncTask
	if err = db.Omit("input_payload", "result_payload").Where("user_id = ?", ownerID).
		Order("id DESC").Limit(taskListLimit).Find(&tasks).Error; err != nil {
		return nil, err
	}
	items := make([]map[string]interface{}, 0, len(tasks))
	for _, task := range tasks {
		items = append(items, taskView(task))
	}
	return map[string]interface{}{"tasks": items}, nil
}

// TaskCancel 只取消还在排队的任务。执行中、已结束和非本人的任务统一返回参数错误。
func TaskCancel(ctx context.Context, input interface{}) (interface{}, error) {
	taskID, ownerID, db, err := taskRequest(ctx, input)
	if err != nil {
		return nil, err
	}
	cancelled, err := finishWhere(db, taskID, outcome{processStatus: ProcessStatusCancelled},
		"user_id = ? AND run_status = ?", ownerID, RunStatusQueued)
	if err != nil {
		return nil, err
	}
	if !cancelled {
		return nil, xjb_api_error_code.ErrInvalidArguments
	}
	return map[string]interface{}{"cancelled": true, "task_id": taskID}, nil
}

func taskView(task *xjb_api_async_task_model.XJBAPIAsyncTask) map[string]interface{} {
	item := map[string]interface{}{
		"task_id":          task.TaskID,
		"method":           task.Method,
		"run_status":       task.RunStatus,
		"process_status":   task.ProcessStatus,
		"progress":         task.Progress,
		"progress_message": task.ProgressMessage,
		"error_code":       task.ErrorCode,
		"error_message":    task.ErrorMessage,
		"created_at":       task.CreatedAt.UTC().Format(time.RFC3339),
	}
	if task.StartedAt != nil {
		item["started_at"] = task.StartedAt.UTC().Format(time.RFC3339)
	}
	if task.CompletedAt != nil {
		item["completed_at"] = task.CompletedAt.UTC().Format(time.RFC3339)
	}
	return item
}
