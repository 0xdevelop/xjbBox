// Package xjb_api_async_task_config 定义异步任务的调度配置。
package xjb_api_async_task_config

import (
	"errors"
	"runtime"
	"strings"
	"time"
)

const defaultPolicyDuration = 10 * time.Second

// CurrentCfgAsyncTask 为空时全部使用缺省值。
var CurrentCfgAsyncTask *XJBAPIAsyncTaskConfig

// XJBAPIAsyncTaskConfig 的键名与 project_template_go 的 policy_cfg 一致，已有配置可以原样沿用。
type XJBAPIAsyncTaskConfig struct {
	// DispatchEnabled 缺省 true。孤儿恢复以本进程在途任务为准，多个实例共用一个库时只能有一个实例开启。
	DispatchEnabled *bool `yaml:"dispatch_enabled,omitempty" json:"dispatch_enabled,omitempty" toml:"dispatch_enabled,omitempty" comment:"是否在本实例执行异步任务；缺省 true。多实例共用一个库时只能有一个为 true"`
	// PolicyDuration 是兜底轮询和周期清理的间隔。新任务受理后立即唤醒执行，不等这个间隔。
	PolicyDuration string `yaml:"policy_duration" json:"policy_duration" toml:"policy_duration" comment:"兜底轮询间隔，Go duration 格式；缺省 10s"`
	WorkersScaller int    `yaml:"workers_scaller" json:"workers_scaller" toml:"workers_scaller" comment:"并发倍率，上限 = CPU 数 × 倍率；缺省 1"`
	// 生命周期从受理时刻起算。关闭时忽略秒数，不暗含任何默认期限。
	TaskLifecycleTimeoutEnabled bool `yaml:"task_lifecycle_timeout_enabled" json:"task_lifecycle_timeout_enabled" toml:"task_lifecycle_timeout_enabled" comment:"是否启用任务整体超时；缺省 false"`
	TaskLifecycleTimeoutSeconds int  `yaml:"task_lifecycle_timeout_seconds" json:"task_lifecycle_timeout_seconds" toml:"task_lifecycle_timeout_seconds" comment:"任务整体超时秒数，启用时必须为正整数"`
	// 次数是首次执行之外允许的重跑次数，0 表示不重跑。
	TaskExecuteRetryLimitEnabled bool `yaml:"task_execute_retry_limit_enabled" json:"task_execute_retry_limit_enabled" toml:"task_execute_retry_limit_enabled" comment:"是否限制中断恢复后的重跑次数；缺省 false"`
	TaskExecuteRetryLimitCount   int  `yaml:"task_execute_retry_limit_count" json:"task_execute_retry_limit_count" toml:"task_execute_retry_limit_count" comment:"允许的重跑次数；0 表示不重跑"`
}

// Validate 在启动期拒绝含义不明的取值。
func (c *XJBAPIAsyncTaskConfig) Validate() error {
	if c == nil {
		return nil
	}
	if strings.TrimSpace(c.PolicyDuration) != "" {
		if duration, err := time.ParseDuration(strings.TrimSpace(c.PolicyDuration)); err != nil || duration <= 0 {
			return errors.New("async task policy_duration must be a positive duration such as 10s")
		}
	}
	if c.TaskLifecycleTimeoutEnabled && c.TaskLifecycleTimeoutSeconds <= 0 {
		return errors.New("async task task_lifecycle_timeout_seconds must be positive when the timeout is enabled")
	}
	if c.TaskExecuteRetryLimitEnabled && c.TaskExecuteRetryLimitCount < 0 {
		return errors.New("async task task_execute_retry_limit_count must not be negative")
	}
	return nil
}

func DispatchEnabled() bool {
	return CurrentCfgAsyncTask == nil || CurrentCfgAsyncTask.DispatchEnabled == nil || *CurrentCfgAsyncTask.DispatchEnabled
}

func CurrentPolicyDuration() time.Duration {
	if CurrentCfgAsyncTask != nil {
		if duration, err := time.ParseDuration(strings.TrimSpace(CurrentCfgAsyncTask.PolicyDuration)); err == nil && duration > 0 {
			return duration
		}
	}
	return defaultPolicyDuration
}

func CurrentMaxWorkers() int {
	if CurrentCfgAsyncTask != nil && CurrentCfgAsyncTask.WorkersScaller > 0 {
		return runtime.NumCPU() * CurrentCfgAsyncTask.WorkersScaller
	}
	return runtime.NumCPU()
}

// CurrentTaskLifecycleTimeout 返回 0 表示不限时。
func CurrentTaskLifecycleTimeout() time.Duration {
	if CurrentCfgAsyncTask == nil || !CurrentCfgAsyncTask.TaskLifecycleTimeoutEnabled {
		return 0
	}
	return time.Duration(CurrentCfgAsyncTask.TaskLifecycleTimeoutSeconds) * time.Second
}

// CurrentRetryLimit 返回允许的重跑次数；enforced 为 false 表示不限制。
func CurrentRetryLimit() (count int, enforced bool) {
	if CurrentCfgAsyncTask == nil || !CurrentCfgAsyncTask.TaskExecuteRetryLimitEnabled {
		return 0, false
	}
	return CurrentCfgAsyncTask.TaskExecuteRetryLimitCount, true
}
