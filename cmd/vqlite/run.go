package vqlite

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	"vqlite/config"
	"vqlite/grpc_handlers" // 新增: 引入 gRPC handlers
	"vqlite/pb"            // 新增: 引入生成的 pb
	routes "vqlite/routers"

	"google.golang.org/grpc" // 新增: 引入 gRPC
)

const (
	RunCmd = "run"
)

type run struct {
	host string
	port string
}

func (c *run) execute(args []string, flags *flag.FlagSet) {
	// --- 配置解析 ---
	httpHost := config.GlobalConfig.ServiceConfig.Host
	httpPort := config.GlobalConfig.ServiceConfig.Port
	grpcPort := config.GlobalConfig.ServiceConfig.GrpcPort
	httpAddr := fmt.Sprintf("%s:%d", httpHost, httpPort)
	grpcAddr := fmt.Sprintf("%s:%d", httpHost, grpcPort)

	// --- 启动 gRPC 服务器 ---
	lis, err := net.Listen("tcp", grpcAddr)
	if err != nil {
		log.Fatalf("failed to listen for gRPC: %v", err)
	}
	// 创建 gRPC 服务器实例
	grpcServer := grpc.NewServer()
	// 注册我们的服务实现
	pb.RegisterVQLiteServiceServer(grpcServer, grpc_handlers.NewVQLiteGrpcServer())
	// 在 goroutine 中启动 gRPC 服务器，避免阻塞
	go func() {
		log.Printf("gRPC server listening at %s", grpcAddr)
		if err := grpcServer.Serve(lis); err != nil && err != grpc.ErrServerStopped {
			log.Fatalf("failed to serve gRPC: %v", err)
		}
	}()

	// --- 启动 Gin HTTP 服务器 ---
	ginRouter := routes.InitRouter()
	httpServer := &http.Server{
		Addr:    httpAddr,
		Handler: ginRouter,
	}

	// 在 goroutine 中启动 HTTP 服务器，避免阻塞
	go func() {
		log.Printf("HTTP server listening at %s", httpAddr)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("HTTP server failed to listen: %s\n", err)
		}
	}()

	// --- 实现优雅停机 ---
	// 创建一个 channel 来接收系统信号
	quit := make(chan os.Signal, 1)
	// 监听 SIGINT (Ctrl+C) 和 SIGTERM 信号
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	// 阻塞主 goroutine，直到接收到关闭信号
	<-quit
	log.Println("Shutting down servers...")

	// 创建一个有超时的 context，用于通知服务器有 5 秒钟时间来处理现有请求
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 优雅地关闭 gRPC 服务器
	grpcServer.GracefulStop()
	log.Println("gRPC server stopped gracefully.")

	// 优雅地关闭 HTTP 服务器
	if err := httpServer.Shutdown(ctx); err != nil {
		log.Fatal("HTTP server forced to shutdown:", err)
	}
	log.Println("HTTP server stopped gracefully.")

	log.Println("Server exiting.")
}

func (c *run) formatFlags(args []string, flags *flag.FlagSet) {
	flags.StringVar(&c.host, "host", "127.0.0.1", "VQLite service address")
	flags.StringVar(&c.port, "port", "8880", "VQLite service port")
	if err := flags.Parse(args[2:]); err != nil {
		os.Exit(-1)
	}
}
