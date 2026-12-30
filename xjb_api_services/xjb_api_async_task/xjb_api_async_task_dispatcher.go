package xjb_api_async_task

import (
	"context"
	"sync"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_async_task/xjb_api_async_task_config"
	"github.com/0xdevelop/xjbBox/xjb_log"
)

// 停止时先等在途任务自然结束，超过宽限期再取消，之后再等一次让它们退出。
const (
	stopGracePeriod  = 5 * time.Second
	stopCancelPeriod = 2 * time.Second
)

// wake 只是提醒调度去查库，任务本身始终以数据库记录为准，丢失一次提醒由轮询兜底。
var wake = make(chan struct{}, 1)

func wakeDispatcher() {
	select {
	case wake <- struct{}{}:
	default:
	}
}

type dispatcher struct {
	maxWorkers int
	taskCtx    context.Context
	pending    sync.WaitGroup

	mutex   sync.Mutex
	workers int
	missed  bool
}

// StartDispatcher 启动任务调度和周期维护，返回停止函数。maintain 随每轮轮询执行一次，可为空。
func StartDispatcher(maintain func(context.Context) error) func() {
	loopCtx, stopLoop := context.WithCancel(context.Background())
	taskCtx, cancelTasks := context.WithCancel(context.Background())
	d := &dispatcher{maxWorkers: xjb_api_async_task_config.CurrentMaxWorkers(), taskCtx: taskCtx}
	interval := xjb_api_async_task_config.CurrentPolicyDuration()
	dispatching := xjb_api_async_task_config.DispatchEnabled()

	d.pending.Add(1)
	go func() {
		defer d.pending.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			if dispatching {
				runMaintenance(loopCtx, "async task expire", expireQueued)
				runMaintenance(loopCtx, "async task recover", recoverInterrupted)
			}
			if maintain != nil {
				runMaintenance(loopCtx, "auth", maintain)
			}
			if dispatching {
				d.startWorker(loopCtx)
			}
			for polling := true; polling; {
				select {
				case <-loopCtx.Done():
					return
				case <-ticker.C:
					polling = false
				case <-wake:
					if dispatching {
						d.startWorker(loopCtx)
					}
				}
			}
		}
	}()

	return func() {
		stopLoop()
		drained := make(chan struct{})
		go func() {
			d.pending.Wait()
			close(drained)
		}()
		select {
		case <-drained:
		case <-time.After(stopGracePeriod):
			cancelTasks()
			select {
			case <-drained:
			case <-time.After(stopCancelPeriod):
				xjb_log.LogErrorf("async tasks did not exit after cancellation; they will be resumed on next start")
			}
		}
		cancelTasks()
	}
}

func runMaintenance(ctx context.Context, name string, run func(context.Context) error) {
	if err := run(ctx); err != nil && ctx.Err() == nil {
		xjb_log.LogErrorf("api maintenance [%s] failed: %v", name, err)
	}
}

// startWorker 在有空闲名额时启动一个 Worker。名额已满时记下错过的提醒，由退出的 Worker 补上。
func (d *dispatcher) startWorker(loopCtx context.Context) {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	if d.workers >= d.maxWorkers {
		d.missed = true
		return
	}
	d.workers++
	d.pending.Add(1)
	go d.work(loopCtx)
}

// work 连续执行任务直到排队区为空。每认领到一条就再唤醒一次调度，积压时 Worker 数随之增加到上限。
func (d *dispatcher) work(loopCtx context.Context) {
	defer d.pending.Done()
	defer func() {
		d.mutex.Lock()
		defer d.mutex.Unlock()
		d.workers--
		if d.missed {
			d.missed = false
			wakeDispatcher()
		}
	}()
	for loopCtx.Err() == nil {
		task, err := claimNext(loopCtx)
		if err != nil {
			if loopCtx.Err() == nil {
				xjb_log.LogErrorf("async task claim failed: %v", err)
			}
			return
		}
		if task == nil {
			return
		}
		wakeDispatcher()
		executeClaimed(d.taskCtx, task)
	}
}
