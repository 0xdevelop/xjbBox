/*
Package xjb_log Log工具
*/
package xjb_log

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_color"
	rotatelogs "github.com/lestrrat-go/file-rotatelogs"
	"github.com/sirupsen/logrus"
)

// ansiEscapeRe 匹配 ANSI 色码,落文件前 strip 用。
var ansiEscapeRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// stripANSIWriter 包一个 io.Writer,写之前去掉 ANSI 色码;Both 模式 file sink 用,避免 \x1b[36m 这种入文件。
type stripANSIWriter struct{ inner io.Writer }

func (w *stripANSIWriter) Write(p []byte) (int, error) {
	_, err := w.inner.Write(ansiEscapeRe.ReplaceAll(p, nil))
	return len(p), err
}

// logSegmentRe 拆分 format 中的占位符 / 中括号 / 普通片段,logF 上色用;
// 包级编译一次(修复:原先每条日志都 MustCompile 一次)。
var logSegmentRe = regexp.MustCompile(`(%[vTsdfqTbcdoxXUeEgGp]+)|(\[|\])|([^%\[\]]+)`)

var (
	currentLogConfig *XJBLogConf
	logConfigOnce    sync.Once
	mainLog          *XJBLog
	mainLogOnce      sync.Once
)

// XJBLogStyle 日志样式
type XJBLogStyle string

const (
	XJBLogStyleDebug   XJBLogStyle = "debug"   // Debug
	XJBLogStyleError   XJBLogStyle = "error"   // Error
	XJBLogStyleWarning XJBLogStyle = "warning" // Warning
	XJBLogStyleInfo    XJBLogStyle = "info"    // Info
	XJBLogStyleTrace   XJBLogStyle = "trace"   // Trace
	XJBLogStyleFatal   XJBLogStyle = "fatal"   // Fatal
	XJBLogStylePanic   XJBLogStyle = "panic"   // Panic
)

// XJBLogSaveType 日志分片类型
type XJBLogSaveType int

const (
	XJBLogSaveTypeDays XJBLogSaveType = iota //按日分片
	XJBLogSaveHours                          //按小时分片
)

func (aFlag XJBLogSaveType) String() string {
	switch aFlag {
	case XJBLogSaveTypeDays:
		return "Days"
	case XJBLogSaveHours:
		return "Hours"
	default:
		return "Unknown"
	}
}

type XJBLogConf struct {
	productName       string
	productLogDir     string
	enableSaveLogFile bool
	keepStdout        bool // enableSaveLogFile=true 时是否同时保留 stdout(双输出);=false 时无效
	logLeve           XJBLogStyle
	logMaxSaveDays    int64
	logSaveType       XJBLogSaveType
}

func instanceConfig() *XJBLogConf {
	logConfigOnce.Do(func() {
		currentLogConfig = &XJBLogConf{}
	})
	return currentLogConfig
}

// setupDefaultLog 懒加载默认 mainLog。所有包级 LogXxxf 入口都经它取 logger，多 goroutine
// 首次并发调日志时会同时跑到这里——故用 mainLogOnce 收口「check-then-act」，保证 mainLog 只
// 被创建一次、并发安全（对齐文件内已有的 logConfigOnce 风格）。原裸 if 判断（无锁读写包级
// mainLog）在并发下是 data race（go test -race 可复现）。
func setupDefaultLog() *XJBLog {
	mainLogOnce.Do(func() {
		if mainLog == nil {
			mainLog = NewXJBLog(
				strings.ToLower(instanceConfig().productName),
			)
		}
	})
	return mainLog
}

type XJBLog struct {
	sync.RWMutex
	saveFileEnabled bool
	keepStdout      bool           // saveFileEnabled=true 时是否同时保留 stdout(双输出)
	logger          *logrus.Logger // 添加这一行
	modelName       string
	logDir          string
	logDirWithDate  string
	entryTime       time.Time              // 日志初始化时间,留作后续比对使用
	lastCheckTime   time.Time              // 记录最后一次检查时间,用作日志轮转
	rotateHandle    *rotatelogs.RotateLogs // 当前 file sink 句柄;nil = 创建失败,file 路不可用
	rotateHandleDir string                 // rotateHandle 归属的日期目录(日切重建失败沿用旧句柄时与 logDirWithDate 不同)
}

func GetProjectName() string {
	return instanceConfig().productName
}

func GetLogLevel() XJBLogStyle {
	return instanceConfig().logLeve
}

func GetProductMainLogDir() string {
	return instanceConfig().productLogDir
}

// logF 快捷日志Function，含模块字段封装
// Params [style] log类型  fatal、trace、info、warning、error、debug
// Params [format] 模块名称：自定义字符串
// Params [args...] 模块名称：自定义字符串
func (aLog *XJBLog) logF(style XJBLogStyle, format string, args ...interface{}) {
	aLog.Lock()
	defer aLog.Unlock()

	colorFormat := format
	// stdout 在场(只 stdout 或 stdout+file 双输出)就上色;只 file 时不上色保文件干净。
	// Both 模式 stdout 拿带 ANSI 的 string;file sink 在 SetOutput 时已 wrap stripANSIWriter,落盘前 strip 掉。
	if aLog.saveFileEnabled == false || aLog.keepStdout {
		// 对每个占位符、非占位符片段和'['、']'进行迭代，为它们添加相应的颜色
		colorFormat = logSegmentRe.ReplaceAllStringFunc(format, func(s string) string {
			switch {
			case strings.HasPrefix(s, "%"):
				return fmt.Sprintf("%s%s%s", xjb_color.ANSIColorForegroundBrightYellow, s, xjb_color.ANSIColorReset)
			case s == "[" || s == "]":
				return s // 保持 `[` 和 `]` 的原始颜色
			default:
				if style == XJBLogStyleError {
					return fmt.Sprintf("%s%s%s", xjb_color.ANSIColorForegroundBrightRed, s, xjb_color.ANSIColorReset)
				} else if style == XJBLogStyleInfo {
					return fmt.Sprintf("%s%s%s", xjb_color.ANSIColorForegroundBrightGreen, s, xjb_color.ANSIColorReset)
				} else {
					return fmt.Sprintf("%s%s%s", xjb_color.ANSIColorForegroundBrightCyan, s, xjb_color.ANSIColorReset)
				}
			}
		})
	}

	if style != XJBLogStyleInfo {
		pc, _, _, _ := runtime.Caller(2)
		fullName := runtime.FuncForPC(pc).Name()

		lastDot := strings.LastIndex(fullName, ".")
		if lastDot == -1 || lastDot == 0 || lastDot == len(fullName)-1 {
			return
		}
		callerClass := fullName[:lastDot]
		method := fullName[lastDot+1:]

		prefixFormat := fmt.Sprintf("[pkg--%s--][method--%s--] ", callerClass, method)
		colorFormat = prefixFormat + colorFormat
	}

	switch style {
	case XJBLogStyleFatal:
		aLog.logger.Fatalf(colorFormat, args...)
	case XJBLogStyleTrace:
		aLog.logger.Tracef(colorFormat, args...)
	case XJBLogStyleInfo:
		aLog.logger.Infof(colorFormat, args...)
	case XJBLogStyleWarning:
		aLog.logger.Warnf(colorFormat, args...)
	case XJBLogStyleError:
		aLog.logger.Errorf(colorFormat, args...)
	case XJBLogStyleDebug:
		aLog.logger.Debugf(colorFormat, args...)
	case XJBLogStylePanic:
		aLog.logger.Panicf(colorFormat, args...)
	}
}

// LogInfof format格式化log--info信息
func (aLog *XJBLog) LogInfof(format string, args ...interface{}) {
	aLog.logF(XJBLogStyleInfo, format, args...)
}

// LogErrorf format格式化log--error信息
func (aLog *XJBLog) LogErrorf(format string, args ...interface{}) {
	aLog.logF(XJBLogStyleError, format, args...)
}

// LogDebugf format格式化log--debug信息
func (aLog *XJBLog) LogDebugf(format string, args ...interface{}) {
	aLog.logF(XJBLogStyleDebug, format, args...)
}

// LogTracef format格式化log--Trace信息
func (aLog *XJBLog) LogTracef(format string, args ...interface{}) {
	aLog.logF(XJBLogStyleTrace, format, args...)
}

// LogFatalf format格式化log--Fatal信息 !!!慎用，使用后程序会退出!!!
func (aLog *XJBLog) LogFatalf(format string, args ...interface{}) {
	aLog.logF(XJBLogStyleFatal, format, args...)
}

// LogWarnf format格式化log--Warning信息
func (aLog *XJBLog) LogWarnf(format string, args ...interface{}) {
	aLog.logF(XJBLogStyleWarning, format, args...)
}

// determineRotationTime 辅助函数：根据日志保存类型决定轮转时间
func determineRotationTime(logSaveType XJBLogSaveType) time.Duration {
	switch logSaveType {
	case XJBLogSaveHours:
		return time.Hour
	case XJBLogSaveTypeDays:
		return time.Hour * 24
	default:
		return time.Hour * 24 // 默认按天轮转
	}
}

func newLogSaveHandler(gtLog *XJBLog) (rotateLogger *rotatelogs.RotateLogs) {
	// 确保日志目录存在
	err := os.MkdirAll(gtLog.logDir, 0755)
	if err != nil {
		fmt.Printf("%s", err)
		return nil
	}
	logFilePath := fmt.Sprintf("%s/run", gtLog.logDirWithDate)
	linkLogFilePath := fmt.Sprintf("%s/run.log", gtLog.logDir)

	/* 日志轮转相关函数
	   `WithLinkName` 为最新的日志建立软连接
	   `WithRotationTime` 设置日志分割的时间，隔多久分割一次
	   WithMaxAge 和 WithRotationCount二者只能设置一个
	    `WithMaxAge` 设置文件清理前的最长保存时间
	    `WithRotationCount` 设置文件清理前最多保存的个数
	*/
	writer, err := rotatelogs.New(
		logFilePath+".%Y-%m-%d_%H.log",
		// 文件名与日期目录同用 UTC。rotatelogs 默认 Local 时钟,与 UTC 命名的日期目录裂脑:
		// UTC+8 机器每天本地 00:00-08:00,新一天(本地)的文件落在旧 UTC 日期目录里
		rotatelogs.WithClock(rotatelogs.UTC),
		rotatelogs.WithLinkName(linkLogFilePath),
		rotatelogs.WithMaxAge(time.Duration(instanceConfig().logMaxSaveDays)*24*time.Hour),
		rotatelogs.WithRotationTime(determineRotationTime(instanceConfig().logSaveType)),
	)
	if err != nil {
		// 处理错误
		fmt.Println("Error setting up log writer:", err)
		return nil
	}
	return writer
}

// wireOutput 把当前可用输出接到 logger(只接线,不创建句柄):
//
//	saveFileEnabled=false 或 rotateHandle=nil → 只 stdout
//	rotateHandle 在,keepStdout=false          → 只 file
//	rotateHandle 在,keepStdout=true           → stdout + file(file 端 strip ANSI)
//
// 句柄的创建见 NewXJBLog,日切重建见 checkAndUpdateLogDir。
// 修复前 nil 句柄被直接包进 MultiWriter,后台维护 goroutine 首次写日志即 SIGSEGV。
// 并发约束:仅允许 NewXJBLog(goroutine 启动前)或持有 aLog 锁的调用方使用。
func (aLog *XJBLog) wireOutput() {
	switch {
	case aLog.saveFileEnabled && aLog.rotateHandle != nil && aLog.keepStdout:
		aLog.logger.SetOutput(io.MultiWriter(os.Stdout, &stripANSIWriter{inner: aLog.rotateHandle}))
	case aLog.saveFileEnabled && aLog.rotateHandle != nil:
		aLog.logger.SetOutput(aLog.rotateHandle)
	default:
		aLog.logger.SetOutput(os.Stdout)
	}
}

// NewXJBLog 添加XJBLog模块
func NewXJBLog(modelName string) *XJBLog {
	currentTime := time.Now().UTC()

	gtLog := &XJBLog{
		modelName:      modelName,
		logDir:         fmt.Sprintf("%s/%s", instanceConfig().productLogDir, modelName),
		logDirWithDate: fmt.Sprintf("%s/%s/%s", instanceConfig().productLogDir, modelName, currentTime.Format("2006-01-02")),
		logger:         logrus.New(),
		entryTime:      currentTime,
		lastCheckTime:  currentTime,
	}

	// 初始化日志设置（代码简化，具体初始化逻辑可以根据需要调整）
	gtLog.logger.SetFormatter(&logrus.TextFormatter{
		ForceColors:     true,
		FullTimestamp:   true,
		TimestampFormat: "2006-01-02 15:04:05Z07:00",
	})

	gtLog.logger.SetLevel(logrus.TraceLevel)

	// 根据LogLevel设置logrus的日志级别
	switch instanceConfig().logLeve {
	case XJBLogStyleFatal:
		gtLog.logger.SetLevel(logrus.FatalLevel)
	case XJBLogStyleTrace:
		gtLog.logger.SetLevel(logrus.TraceLevel)
	case XJBLogStyleInfo:
		gtLog.logger.SetLevel(logrus.InfoLevel)
	case XJBLogStyleWarning:
		gtLog.logger.SetLevel(logrus.WarnLevel)
	case XJBLogStyleError:
		gtLog.logger.SetLevel(logrus.ErrorLevel)
	case XJBLogStyleDebug:
		gtLog.logger.SetLevel(logrus.DebugLevel)
	default:
		gtLog.logger.SetLevel(logrus.InfoLevel)
	}

	gtLog.saveFileEnabled = instanceConfig().enableSaveLogFile
	gtLog.keepStdout = instanceConfig().keepStdout

	// file sink 启动装配。建失败不 fatal 不崩溃:stderr 报因,接现有可用通道继续跑。
	// 句柄重建只随日切发生(见 checkAndUpdateLogDir);运行中写失败的探测与恢复
	// 本库不承诺——不宣称没有覆盖的能力。
	if gtLog.saveFileEnabled {
		if rLog := newLogSaveHandler(gtLog); rLog != nil {
			gtLog.rotateHandle = rLog
			gtLog.rotateHandleDir = gtLog.logDirWithDate
		} else {
			fmt.Fprintf(os.Stderr, "[xjb_log] log file sink unavailable, continue without file sink [dir=%s]\n", gtLog.logDir)
		}
	}
	gtLog.wireOutput()

	// 启动日志维护 Goroutine，首次执行完成后继续初始化操作
	gtLog.startLogMaintenance(func(done chan struct{}) {
		// 在这里执行首次操作，比如检查日志目录和初始化逻辑
		gtLog.LogInfof("[%s] log policy started\n", gtLog.modelName)
		// 通知首次任务完成
		close(done)
	})

	return gtLog
}

// LogInfof format格式化log--info信息
func LogInfof(format string, args ...interface{}) {
	setupDefaultLog().logF(XJBLogStyleInfo, format, args...)
}

// LogErrorf format格式化log--error信息
func LogErrorf(format string, args ...interface{}) {
	setupDefaultLog().logF(XJBLogStyleError, format, args...)
}

// LogDebugf format格式化log--debug信息
func LogDebugf(format string, args ...interface{}) {
	setupDefaultLog().logF(XJBLogStyleDebug, format, args...)
}

// LogTracef format格式化log--Trace信息
func LogTracef(format string, args ...interface{}) {
	setupDefaultLog().logF(XJBLogStyleTrace, format, args...)
}

// LogFatalf format格式化log--Fatal信息 !!!慎用，使用后程序会退出!!!
func LogFatalf(format string, args ...interface{}) {
	setupDefaultLog().logF(XJBLogStyleFatal, format, args...)
}

// LogWarnf format格式化log--Warning信息
func LogWarnf(format string, args ...interface{}) {

	setupDefaultLog().logF(XJBLogStyleWarning, format, args...)
}

// SetupLogTools 初始化日志。keepStdout 仅在 enableSaveLogFile=true 时有效:true=stdout+file 双输出,false=只 file。
func SetupLogTools(productName string, enableSaveLogFile bool, keepStdout bool, logLeve XJBLogStyle, logMaxSaveDays int64, logSaveType XJBLogSaveType, productLogDir string) {
	instanceConfig().productName = productName
	instanceConfig().enableSaveLogFile = enableSaveLogFile
	instanceConfig().keepStdout = keepStdout
	instanceConfig().logLeve = logLeve
	instanceConfig().logMaxSaveDays = logMaxSaveDays
	instanceConfig().logSaveType = logSaveType
	instanceConfig().productLogDir = productLogDir

	if productLogDir == "" {
		if runtime.GOOS == "linux" {
			instanceConfig().productLogDir = fmt.Sprintf("%s/%s", "/var/log", strings.ToLower(instanceConfig().productName))
		} else {
			instanceConfig().productLogDir = "./logs"
		}
	}

	if mainLog == nil {
		setupDefaultLog()
	}
}
