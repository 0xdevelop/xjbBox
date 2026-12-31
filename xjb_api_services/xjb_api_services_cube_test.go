package xjb_api_services

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_database"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_grpc/xjb_api_grpc_protobuf"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_user"
	"github.com/coder/websocket"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/structpb"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 立方体边长，缺省 8。设为 100 即 100 个调用方 × 每方 100 个并发调用 × 100 轮，共一百万次。
const testCubeSizeEnv = "XJB_API_TEST_CUBE"

// 六个阶段按轮次比例划分，每个阶段压不同的读写路径。
const (
	cubeRead    = iota // 只读：身份与参数
	cubeWrite          // 并发读改写同一批行
	cubeAsync          // 提交异步任务
	cubeAccess         // 登录专用方法，API key 必须被拒
	cubeRotate         // 一边调用一边换凭证
	cubeRevoked        // 部分凭证已吊销
	cubeStageEnd
)

type cubeInput struct {
	X int `json:"x"`
	Y int `json:"y"`
	Z int `json:"z"`
}

type cubeOutput struct {
	cubeInput
	User string `json:"user"`
}

type cubeCounter struct {
	ID    int `gorm:"primaryKey;autoIncrement:false"`
	Value int
}

type cubeCaller struct {
	index    int
	userID   string
	email    string
	isKey    bool
	session  string
	token    atomic.Value // 当前凭证
	revoked  bool
	sendMany func(token string, name string, z int, size int) ([]string, error)
}

// TestCallCube 检查大量调用交错时身份、参数、响应、数据库写入和异步任务都不串、不丢、不重。
func TestCallCube(t *testing.T) {
	size := 8
	if value := os.Getenv(testCubeSizeEnv); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < cubeStageEnd {
			t.Fatalf("%s must be an integer of at least %d", testCubeSizeEnv, cubeStageEnd)
		}
		size = parsed
	}
	db := openSDKTestDB(t)
	if dsn := os.Getenv(testMysqlDSNEnv); dsn != "" {
		var err error
		if db, err = gorm.Open(mysql.Open(dsn), &gorm.Config{}); err != nil {
			t.Fatal(err)
		}
		pool, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		pool.SetMaxOpenConns(64)
		pool.SetMaxIdleConns(64)
		t.Cleanup(func() { _ = pool.Close() })
	}
	runCube(t, db, size)
}

func runCube(t *testing.T, db *gorm.DB, size int) {
	if err := db.AutoMigrate(&cubeCounter{}); err != nil {
		t.Fatal(err)
	}
	for y := range size {
		if err := db.Save(&cubeCounter{ID: y + 1}).Error; err != nil {
			t.Fatal(err)
		}
	}

	var hooked, taskRuns atomic.Int64
	var taskSeen sync.Map
	echo := func(ctx context.Context, input cubeInput) (cubeOutput, error) {
		caller, err := Caller(ctx)
		if err != nil {
			return cubeOutput{}, err
		}
		return cubeOutput{cubeInput: input, User: caller.UserID}, nil
	}
	ports := freePorts(t, 4)
	options := testOptions(db, ports)
	options.Auth = asyncOptions(db, 0).Auth
	options.Auth.Session.AccessTokenTTLSeconds, options.Auth.Session.RefreshTokenTTLSeconds = 7200, 7200
	options.AsyncTask = &XJBAPIAsyncTaskConfig{PolicyDuration: "1s", WorkersScaller: 2}
	options.Methods = []XJBAPIMethod{
		APIKeyMethod("cube.read", "", echo),
		LoginMethod("cube.login", "", echo),
		APIKeyMethod("cube.write", "", func(ctx context.Context, input cubeInput) (cubeOutput, error) {
			// 先读后写同一行：隔离或加锁有误就会丢更新。
			err := xjb_api_database.WriteTransaction(db.WithContext(ctx), &cubeCounter{}, func(tx *gorm.DB) error {
				var counter cubeCounter
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&counter, "id = ?", input.Y+1).Error; err != nil {
					return err
				}
				return tx.Model(&counter).Update("value", counter.Value+1).Error
			})
			if err != nil {
				return cubeOutput{}, err
			}
			return echo(ctx, input)
		}),
		APIKeyMethod("cube.async", "", func(ctx context.Context, input cubeInput) (cubeOutput, error) {
			taskRuns.Add(1)
			if _, repeated := taskSeen.LoadOrStore(AsyncTask(ctx).TaskID, input); repeated {
				t.Errorf("task %s ran twice", AsyncTask(ctx).TaskID)
			}
			return echo(ctx, input)
		}).RunAsync(),
	}
	options.BeforeReturn = func(ctx context.Context, result XJBAPIMethodResult) (interface{}, error) {
		if output, ok := result.Value.(cubeOutput); ok && result.Err == nil {
			hooked.Add(1)
			if caller, err := Caller(ctx); err != nil || caller.UserID != output.User {
				t.Errorf("callback caller does not match the method caller: %v %v", caller, err)
			}
		}
		return result.Value, result.Err
	}
	startAsync(t, options)

	callers := newCubeCallers(t, db, ports, size)
	owners := map[string]int{}
	for _, caller := range callers {
		owners[caller.userID] = caller.index
	}

	stageOf := func(z int) int { return z * cubeStageEnd / size }
	writeRows := max(1, size/10) // 写库和建任务较重，只占每批的一部分
	wantHooked, wantWrites, wantTasks := int64(0), 0, 0
	// 同时活跃的调用方不超过 CPU 数的两倍，压的是交错而不是把机器占满。
	active := make(chan struct{}, 2*runtime.GOMAXPROCS(0))
	began, previousStage := time.Now(), -1
	for z := range size {
		stage := stageOf(z)
		if stage != previousStage {
			t.Logf("stage %d starts at round %d after %s", stage, z, time.Since(began).Round(time.Millisecond))
			previousStage = stage
			if stage == cubeRevoked {
				for _, caller := range callers {
					if caller.index%5 == 0 {
						caller.revoke(t, ports[0])
					}
				}
			}
		}
		var round sync.WaitGroup
		for _, caller := range callers {
			round.Add(1)
			go func() {
				defer round.Done()
				active <- struct{}{}
				defer func() { <-active }()
				method, denied := "cube.read", caller.revoked
				switch stage {
				case cubeWrite:
					method = "cube.write"
				case cubeAsync:
					method = "cube.async"
				case cubeAccess:
					method = "cube.login"
					denied = denied || caller.isKey
				case cubeRotate:
					if z%2 == caller.index%2 {
						defer caller.rotate(t, ports[0])()
					}
				}
				count := size
				if stage == cubeWrite || stage == cubeAsync {
					count = writeRows
				}
				caller.checkBatch(t, method, z, count, denied, stage == cubeAsync)
				if count < size { // 同一轮里读写混跑
					caller.checkBatch(t, "cube.read", z, size, false, false)
				}
			}()
		}
		round.Wait()
		for _, caller := range callers {
			switch {
			case stage == cubeWrite:
				wantWrites++
				wantHooked += int64(writeRows + size)
			case stage == cubeAsync:
				wantTasks += writeRows
				wantHooked += int64(writeRows + size)
			case caller.revoked, stage == cubeAccess && caller.isKey:
			default:
				wantHooked += int64(size)
			}
		}
		if t.Failed() {
			t.Fatalf("stopped after round %d", z)
		}
	}
	t.Logf("%d rounds finished in %s", size, time.Since(began).Round(time.Millisecond))

	for deadline := time.Now().Add(60 * time.Second); taskRuns.Load() < int64(wantTasks) && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	StopAPIServices() // 等在途任务写完结果
	if hooked.Load() != wantHooked {
		t.Errorf("callback ran %d times, want %d", hooked.Load(), wantHooked)
	}
	var counters []cubeCounter
	if err := db.Order("id").Find(&counters).Error; err != nil {
		t.Fatal(err)
	}
	for _, counter := range counters {
		want := 0
		if counter.ID <= writeRows {
			want = wantWrites
		}
		if counter.Value != want {
			t.Errorf("row %d = %d, want %d: updates were lost or duplicated", counter.ID, counter.Value, want)
		}
	}
	var tasks []struct {
		UserID         string
		ProcessStatus  string
		ExecutionCount int
		ResultPayload  string
	}
	if err := db.Table("async_tasks").Select("user_id, process_status, execution_count, result_payload").Where("method = ?", "cube.async").Find(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	if len(tasks) != wantTasks {
		t.Errorf("tasks = %d, want %d", len(tasks), wantTasks)
	}
	for _, task := range tasks {
		var output cubeOutput
		if err := json.Unmarshal([]byte(task.ResultPayload), &output); err != nil || task.ProcessStatus != "success" || task.ExecutionCount != 1 ||
			output.User != task.UserID || owners[task.UserID] != output.X {
			t.Fatalf("task belongs to %s (caller %d) but recorded %+v", task.UserID, owners[task.UserID], task)
		}
	}
}

// checkBatch 并发发出一批调用，逐个核对响应属于自己、参数是自己发的。
func (caller *cubeCaller) checkBatch(t *testing.T, method string, z int, count int, denied bool, receipt bool) {
	results, err := caller.sendMany(caller.token.Load().(string), method, z, count)
	if err != nil {
		t.Errorf("caller %d round %d %s: %v", caller.index, z, method, err)
		return
	}
	for y, payload := range results {
		var output cubeOutput
		var failure struct {
			Code int `json:"error_code"`
		}
		switch {
		case denied:
			if json.Unmarshal([]byte(payload), &failure) != nil || failure.Code != 10004 {
				t.Errorf("caller %d round %d call %d %s: want denied, got %s", caller.index, z, y, method, payload)
			}
		case receipt:
			if !strings.Contains(payload, `"task_id"`) {
				t.Errorf("caller %d round %d call %d %s: no receipt: %s", caller.index, z, y, method, payload)
			}
		default:
			if json.Unmarshal([]byte(payload), &output) != nil || output != (cubeOutput{cubeInput{caller.index, y, z}, caller.userID}) {
				t.Errorf("caller %d round %d call %d %s: crossed response %s", caller.index, z, y, method, payload)
			}
		}
	}
}

// rotate 在本批调用进行的同时换一个凭证，返回的函数等换完。旧的登录和旧 key 仍然有效，直到明确吊销。
func (caller *cubeCaller) rotate(t *testing.T, port int) func() {
	done := make(chan struct{})
	go func() {
		defer close(done)
		if caller.isKey {
			caller.token.Store(callOK(t, port, caller.session, "auth.api_key.issue", map[string]interface{}{"name": "rotated"})["api_key"].(string))
			return
		}
		caller.session = callOK(t, port, "", "auth.login.email", map[string]interface{}{
			"login_method": "password", "email": caller.email, "password": asyncTestPassword,
		})["jwt_token"].(string)
		caller.token.Store(caller.session)
	}()
	return func() { <-done }
}

func (caller *cubeCaller) revoke(t *testing.T, port int) {
	t.Helper()
	caller.revoked = true
	if !caller.isKey {
		callOK(t, port, caller.session, "auth.logout", nil)
		return
	}
	prefix := caller.token.Load().(string)[:12]
	var keys []struct {
		ID     string `json:"api_key_id"`
		Prefix string `json:"key_prefix"`
	}
	_, payload := postJSON(t, port, map[string]string{"Authorization": "Bearer " + caller.session}, toolCallBody("1", "auth.api_key.list"))
	var envelope jsonRPCCall
	if err := json.Unmarshal([]byte(payload), &envelope); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(resultText(t, envelope.Result)), &keys); err != nil {
		t.Fatal(err)
	}
	for _, key := range keys {
		if key.Prefix == prefix {
			callOK(t, port, caller.session, "auth.api_key.revoke", map[string]interface{}{"api_key_id": key.ID})
			return
		}
	}
	t.Fatalf("current API key of caller %d is not listed", caller.index)
}

func newCubeCallers(t *testing.T, db *gorm.DB, ports []int, size int) []*cubeCaller {
	t.Helper()
	run := time.Now().UnixNano()
	client := &http.Client{Timeout: time.Minute, Transport: &http.Transport{MaxIdleConnsPerHost: 16 * size}}
	t.Cleanup(client.CloseIdleConnections)
	callers := make([]*cubeCaller, size)
	for index := range callers {
		caller := &cubeCaller{index: index, isKey: index/4%2 == 1, email: fmt.Sprintf("cube%d.%d@example.com", index, run)}
		user, err := xjb_api_user.Create(db, fmt.Sprintf("c%d_%d", index, run%1e9), caller.email, asyncTestPassword, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		caller.userID = user.UserID
		if caller.isKey {
			caller.session = callOK(t, ports[0], "", "auth.login.email", map[string]interface{}{
				"login_method": "password", "email": caller.email, "password": asyncTestPassword,
			})["jwt_token"].(string)
		}
		caller.rotate(t, ports[0])()
		switch index % 4 {
		case 0:
			caller.sendMany = cubeHTTP(client, ports[0], index)
		case 1:
			caller.sendMany = cubeHTTP(client, ports[1], index)
		case 2:
			caller.sendMany = cubeWebSocket(ports[2], index)
		default:
			caller.sendMany = cubeGRPC(t, ports[3], index)
		}
		callers[index] = caller
	}
	return callers
}

func cubeBody(name string, x int, y int, z int) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":"%d","method":"tools/call","params":{"name":"%s","arguments":{"x":%d,"y":%d,"z":%d}}}`, y, name, x, y, z)
}

// cubeText 核对响应编号并取出业务结果。
func cubeText(payload []byte, y int) (string, error) {
	var envelope struct {
		ID     string `json:"id"`
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return "", err
	}
	if len(envelope.Result.Content) != 1 || (y >= 0 && envelope.ID != strconv.Itoa(y)) {
		return "", fmt.Errorf("unexpected response for id %d: %s", y, payload)
	}
	return envelope.Result.Content[0].Text, nil
}

// cubeParallel 用有限的并发执行一批调用。
func cubeParallel(count int, run func(y int) (string, error)) ([]string, error) {
	results, failures := make([]string, count), make([]error, count)
	slots := make(chan struct{}, 8)
	var group sync.WaitGroup
	for y := range count {
		group.Add(1)
		slots <- struct{}{}
		go func() {
			defer group.Done()
			results[y], failures[y] = run(y)
			<-slots
		}()
	}
	group.Wait()
	for _, err := range failures {
		if err != nil {
			return nil, err
		}
	}
	return results, nil
}

func cubeHTTP(client *http.Client, port int, x int) func(string, string, int, int) ([]string, error) {
	return func(token string, name string, z int, count int) ([]string, error) {
		return cubeParallel(count, func(y int) (string, error) {
			request, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(port)+"/", strings.NewReader(cubeBody(name, x, y, z)))
			if err != nil {
				return "", err
			}
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Accept", "application/json, text/event-stream")
			request.Header.Set("Authorization", "Bearer "+token)
			response, err := client.Do(request)
			if err != nil {
				return "", err
			}
			defer response.Body.Close()
			payload, err := io.ReadAll(response.Body)
			if err != nil {
				return "", err
			}
			return cubeText(payload, y)
		})
	}
}

// cubeWebSocket 一条连接上一次发出整批，再按编号收回，响应顺序可以打乱。凭证在握手时确定，所以每批一条连接。
func cubeWebSocket(port int, x int) func(string, string, int, int) ([]string, error) {
	return func(token string, name string, z int, count int) ([]string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		connection, _, err := websocket.Dial(ctx, "ws://127.0.0.1:"+strconv.Itoa(port)+"/", &websocket.DialOptions{
			HTTPHeader: http.Header{"Authorization": {"Bearer " + token}},
		})
		if err != nil {
			return nil, err
		}
		defer connection.CloseNow()
		sent := make(chan error, 1)
		go func() {
			for y := range count {
				if err := connection.Write(ctx, websocket.MessageText, []byte(cubeBody(name, x, y, z))); err != nil {
					sent <- err
					return
				}
			}
			sent <- nil
		}()
		results := make([]string, count)
		for range count {
			_, payload, err := connection.Read(ctx)
			if err != nil {
				return nil, err
			}
			var head struct {
				ID string `json:"id"`
			}
			if err = json.Unmarshal(payload, &head); err != nil {
				return nil, err
			}
			y, err := strconv.Atoi(head.ID)
			if err != nil || y < 0 || y >= count || results[y] != "" {
				return nil, fmt.Errorf("unexpected or repeated response id %q", head.ID)
			}
			if results[y], err = cubeText(payload, y); err != nil {
				return nil, err
			}
		}
		return results, <-sent
	}
}

func cubeGRPC(t *testing.T, port int, x int) func(string, string, int, int) ([]string, error) {
	t.Helper()
	connection, err := grpc.NewClient("127.0.0.1:"+strconv.Itoa(port), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	client := xjb_api_grpc_protobuf.NewAPIServiceClient(connection)
	return func(token string, name string, z int, count int) ([]string, error) {
		ctx, cancel := context.WithTimeout(metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+token), time.Minute)
		defer cancel()
		return cubeParallel(count, func(y int) (string, error) {
			params, err := structpb.NewStruct(map[string]interface{}{
				"name": name, "arguments": map[string]interface{}{"x": x, "y": y, "z": z},
			})
			if err != nil {
				return "", err
			}
			response, err := client.Call(ctx, &xjb_api_grpc_protobuf.CallRequest{RequestId: strconv.Itoa(y), Method: "tools/call", Params: params})
			if err != nil {
				return "", err
			}
			if response.GetRequestId() != strconv.Itoa(y) {
				return "", fmt.Errorf("response id %s for request %d", response.GetRequestId(), y)
			}
			payload, err := json.Marshal(map[string]interface{}{"result": response.GetResult().AsMap()})
			if err != nil {
				return "", err
			}
			return cubeText(payload, -1)
		})
	}
}
