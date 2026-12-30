// Package xjb_api_async_task_model 保存异步任务及其步进记录。
package xjb_api_async_task_model

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// 枚举值在 xjb_api_async_task 的常量、这里的列 comment 和 README 三处同步。

// XJBAPIAsyncTask 的 RunStatus 只表达排队、执行、结束；ProcessStatus 只在结束后填写业务结局。
type XJBAPIAsyncTask struct {
	gorm.Model
	TaskID string `gorm:"type:char(36);not null;uniqueIndex" json:"task_id"`
	// UserID 是受理时的属主快照，无属主为 NULL。bridge 形态存外部 sub，最长 128。
	UserID           *string    `gorm:"size:128;index;comment:受理时的属主，无属主为 NULL" json:"user_id"`
	Method           string     `gorm:"size:191;not null;index" json:"method"`
	RunStatus        string     `gorm:"size:16;not null;index;comment:运行状态 queued 排队 running 执行中 done 已结束" json:"run_status"`
	ProcessStatus    string     `gorm:"size:16;not null;default:'';comment:处理结局 空 未结束 success 成功 failed 业务失败 cancelled 已取消 system_error 系统故障" json:"process_status"`
	Progress         float64    `gorm:"not null;default:0" json:"progress"`
	ProgressMessage  string     `gorm:"size:512" json:"progress_message"`
	ErrorCode        int        `gorm:"not null;default:0" json:"error_code"`
	ErrorMessage     string     `gorm:"size:512" json:"error_message"`
	InputPayload     string     `gorm:"size:16777215" json:"-"`
	ResultPayload    string     `gorm:"size:16777215" json:"-"`
	StartedAt        *time.Time `gorm:"index" json:"started_at"`
	CompletedAt      *time.Time `gorm:"index" json:"completed_at"`
	ExecutionCount   int        `gorm:"not null;default:0;comment:已认领次数，含首次" json:"execution_count"`
	WritebackPending bool       `gorm:"not null;default:false;comment:业务已执行完但结局未写入，禁止重跑" json:"writeback_pending"`
}

// XJBAPIAsyncTaskStep 按 (task_id, step_seq) 追加，不改已有行的阶段内容。
type XJBAPIAsyncTaskStep struct {
	gorm.Model
	TaskID           string     `gorm:"type:char(36);not null;uniqueIndex:idx_async_task_step_seq,priority:1" json:"task_id"`
	StepSeq          int        `gorm:"not null;uniqueIndex:idx_async_task_step_seq,priority:2" json:"step_seq"`
	Attempt          int        `gorm:"not null;default:0" json:"attempt"`
	Step             string     `gorm:"size:64;not null;comment:引擎阶段 accepted claimed requeued finished，或方法声明的业务阶段" json:"step"`
	StepKind         string     `gorm:"size:16;not null;comment:来源 engine 引擎 business 业务" json:"step_kind"`
	RunStatus        string     `gorm:"size:16;not null;comment:写入时的运行状态，取值同任务" json:"run_status"`
	BusinessStatuses string     `gorm:"size:4096;not null;default:'[]'" json:"-"`
	Message          string     `gorm:"size:512;not null;default:''" json:"message"`
	StartedAt        time.Time  `gorm:"not null" json:"started_at"`
	CompletedAt      *time.Time `json:"completed_at"`
}

// 表名是既有部署的数据契约，不随结构体名变化。经 namer 生成，宿主配置的表前缀继续生效。

func (XJBAPIAsyncTask) TableName(namer schema.Namer) string { return namer.TableName("AsyncTask") }

func (XJBAPIAsyncTaskStep) TableName(namer schema.Namer) string {
	return namer.TableName("AsyncTaskStep")
}
