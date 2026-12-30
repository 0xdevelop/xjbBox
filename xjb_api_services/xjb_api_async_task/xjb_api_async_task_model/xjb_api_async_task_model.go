// Package xjb_api_async_task_model 保存异步任务及其步进记录。
package xjb_api_async_task_model

import (
	"time"

	"gorm.io/gorm"
)

// AsyncTask 的 RunStatus 只表达排队、执行、结束；ProcessStatus 只在结束后填写业务结局。
type AsyncTask struct {
	gorm.Model
	TaskID           string     `gorm:"type:char(36);not null;uniqueIndex" json:"task_id"`
	UserID           *string    `gorm:"type:char(36);index" json:"user_id"`
	Method           string     `gorm:"size:191;not null;index" json:"method"`
	RunStatus        string     `gorm:"size:16;not null;index" json:"run_status"`
	ProcessStatus    string     `gorm:"size:16;not null;default:''" json:"process_status"`
	Progress         float64    `gorm:"not null;default:0" json:"progress"`
	ProgressMessage  string     `gorm:"size:512" json:"progress_message"`
	ErrorCode        int        `gorm:"not null;default:0" json:"error_code"`
	ErrorMessage     string     `gorm:"size:512" json:"error_message"`
	InputPayload     string     `gorm:"size:16777215" json:"-"`
	ResultPayload    string     `gorm:"size:16777215" json:"-"`
	StartedAt        *time.Time `gorm:"index" json:"started_at"`
	CompletedAt      *time.Time `gorm:"index" json:"completed_at"`
	ExecutionCount   int        `gorm:"not null;default:0" json:"execution_count"`
	WritebackPending bool       `gorm:"not null;default:false" json:"writeback_pending"`
}

// AsyncTaskStep 按 (task_id, step_seq) 追加，不改已有行的阶段内容。
type AsyncTaskStep struct {
	gorm.Model
	TaskID           string     `gorm:"type:char(36);not null;uniqueIndex:idx_async_task_step_seq,priority:1" json:"task_id"`
	StepSeq          int        `gorm:"not null;uniqueIndex:idx_async_task_step_seq,priority:2" json:"step_seq"`
	Attempt          int        `gorm:"not null;default:0" json:"attempt"`
	Step             string     `gorm:"size:64;not null" json:"step"`
	StepKind         string     `gorm:"size:16;not null" json:"step_kind"`
	RunStatus        string     `gorm:"size:16;not null" json:"run_status"`
	BusinessStatuses string     `gorm:"size:4096;not null;default:'[]'" json:"-"`
	Message          string     `gorm:"size:512;not null;default:''" json:"message"`
	StartedAt        time.Time  `gorm:"not null" json:"started_at"`
	CompletedAt      *time.Time `json:"completed_at"`
}
