package xjb_api_grpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_auth/xjb_api_auth_session"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_config"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_executer"
	"github.com/0xdevelop/xjbBox/xjb_api_services/xjb_api_grpc/xjb_api_grpc_protobuf"
	"github.com/0xdevelop/xjbBox/xjb_log"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"
)

const (
	grpcMaxReceiveMessageSize = 4 << 20
	grpcMaxSendMessageSize    = 8 << 20
)

var (
	grpcServer *grpc.Server
	grpcServed chan struct{}
)

type apiServer struct {
	xjb_api_grpc_protobuf.UnimplementedAPIServiceServer
}

func (server *apiServer) Call(ctx context.Context, request *xjb_api_grpc_protobuf.CallRequest) (*xjb_api_grpc_protobuf.CallResponse, error) {
	if request == nil || request.GetRequestId() == "" {
		return nil, status.Error(codes.InvalidArgument, "request_id is required")
	}

	var params interface{}
	if request.GetParams() != nil {
		params = request.GetParams().AsMap()
	}
	encryptionKey := fmt.Sprintf(
		"%s/%s",
		grpcUserAgent(ctx),
		request.GetRequestId(),
	)
	result, err := xjb_api_executer.APIExecuter(
		xjb_api_auth_session.WithBearerToken(ctx, grpcIncomingMetadata(ctx, "authorization")),
		request.GetMethod(),
		params,
		encryptionKey,
	)
	if err != nil {
		if errors.Is(err, xjb_api_executer.ErrInvalidCall) {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		}
		return nil, status.Error(codes.Internal, "API execution failed")
	}
	resultStruct, err := callToolResultStruct(result)
	if err != nil {
		return nil, status.Error(codes.Internal, "API result encode failed")
	}
	return &xjb_api_grpc_protobuf.CallResponse{
		RequestId: request.GetRequestId(),
		Result:    resultStruct,
	}, nil
}

func callToolResultStruct(result *xjb_api_executer.XJBAPICallToolResult) (*structpb.Struct, error) {
	encoded, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	value := make(map[string]interface{})
	if err = json.Unmarshal(encoded, &value); err != nil {
		return nil, err
	}
	return structpb.NewStruct(value)
}

func grpcUserAgent(ctx context.Context) string {
	return grpcIncomingMetadata(ctx, "user-agent")
}

func grpcIncomingMetadata(ctx context.Context, key string) string {
	incomingMetadata, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	values := incomingMetadata.Get(key)
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func newGRPCServer() *grpc.Server {
	server := grpc.NewServer(
		grpc.MaxRecvMsgSize(grpcMaxReceiveMessageSize),
		grpc.MaxSendMsgSize(grpcMaxSendMessageSize),
	)
	xjb_api_grpc_protobuf.RegisterAPIServiceServer(server, &apiServer{})
	return server
}

func StartAPIServiceWithGRPC(config *xjb_api_config.XJBAPIConfigGRPC) error {
	if grpcServer != nil {
		return errors.New("gRPC server is already running")
	}
	addr := net.JoinHostPort(config.BindAddress, strconv.Itoa(config.Port))
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}

	server := newGRPCServer()
	served := make(chan struct{})
	grpcServer, grpcServed = server, served
	go func() {
		defer close(served)
		xjb_log.LogInfof("gRPC server %s", xjb_api_config.ApiListenServingLine("tcp", config.BindAddress, config.Port, listener.Addr().String()))
		if serveErr := server.Serve(listener); serveErr != nil &&
			!errors.Is(serveErr, grpc.ErrServerStopped) {
			xjb_log.LogErrorf(
				"gRPC server stopped unexpectedly: %v",
				serveErr,
			)
		}
	}()
	return nil
}

// StopAPIServiceWithGRPC 等在途调用结束并释放端口后返回，超过 5 秒强制断开。未启动时不做任何事。
func StopAPIServiceWithGRPC() {
	server := grpcServer
	if server == nil {
		return
	}

	xjb_log.LogInfof("Shutting down gRPC server...")
	stopped := make(chan struct{})
	go func() {
		server.GracefulStop()
		close(stopped)
	}()

	select {
	case <-stopped:
		xjb_log.LogInfof("gRPC server stopped successfully")
	case <-time.After(5 * time.Second):
		server.Stop()
		xjb_log.LogErrorf("gRPC server forced to stop after timeout")
	}
	<-grpcServed
	grpcServer, grpcServed = nil, nil
}
