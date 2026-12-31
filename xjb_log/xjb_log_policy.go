package xjb_log

import (
	"fmt"
	"os"
	"time"
)

func (aLog *XJBLog) startLogMaintenance(firstRunFunc func(done chan struct{})) {
	done := make(chan struct{})

	go func() {
		firstRunDone := false
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()

		for {
			if !firstRunDone {
				aLog.checkAndUpdateLogDir()
				aLog.cleanOldLogs()
				firstRunDone = true
				firstRunFunc(done)
			} else {
				select {
				case <-ticker.C:
					aLog.checkAndUpdateLogDir()
					aLog.cleanOldLogs()
				}
			}
		}
	}()

	<-done
}

// checkAndUpdateLogDir 在 UTC 日期变化时切换日志目录。切换失败时继续写原文件，下次再试。
func (aLog *XJBLog) checkAndUpdateLogDir() {
	aLog.Lock()
	defer aLog.Unlock()

	if !aLog.saveFileEnabled {
		return
	}
	now := time.Now().UTC()
	wantDir := fmt.Sprintf("%s/%s", aLog.logDir, now.Format("2006-01-02"))
	if aLog.logDirWithDate == wantDir {
		return
	}

	aLog.logDirWithDate = wantDir
	rLog := newLogSaveHandler(aLog)
	if rLog == nil {
		fmt.Fprintf(os.Stderr, "[xjb_log] log file sink rebuild failed, keep last sink [dir=%s]\n", wantDir)
		return
	}

	oldHandle := aLog.rotateHandle
	aLog.rotateHandle = rLog
	aLog.rotateHandleDir = wantDir
	aLog.wireOutput()
	if oldHandle != nil {
		_ = oldHandle.Close()
	}
	aLog.lastCheckTime = now
}

func (aLog *XJBLog) cleanOldLogs() {
	if aLog.saveFileEnabled == false {
		return
	}

	dirs, err := os.ReadDir(aLog.logDir)
	if err != nil {
		aLog.logF(XJBLogStyleError, "Error reading log directory: %s\n", err)
		return
	}

	now := time.Now().UTC()
	maxAge := time.Duration(instanceConfig().logMaxSaveDays) * 24 * time.Hour

	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}

		dirPath := fmt.Sprintf("%s/%s", aLog.logDir, dir.Name())

		if dirPath == aLog.logDirWithDate || dirPath == aLog.rotateHandleDir {
			continue
		}

		dirDate, err := time.Parse("2006-01-02", dir.Name())
		if err != nil {
			continue
		}

		if now.Sub(dirDate) > maxAge {
			err := os.RemoveAll(dirPath)
			if err != nil {
				aLog.logF(XJBLogStyleError, "Error removing directory: %s, error: %v\n", dirPath, err)
			} else {
				aLog.logF(XJBLogStyleInfo, "Deleted old log directory: %s\n", dirPath)
			}
		}
	}
}
