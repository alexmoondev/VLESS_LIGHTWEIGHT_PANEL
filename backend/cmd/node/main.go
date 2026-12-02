package main

import (
	"context"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"vlesspanel/backend/internal/nodeapi"
	"vlesspanel/backend/internal/standalone"
)

func main() {
	token := os.Getenv("PLP_NODE_TOKEN")
	if decoded, err := hex.DecodeString(token); err != nil || len(decoded) != 32 {
		log.Fatal("PLP_NODE_TOKEN must contain 64 hexadecimal characters")
	}
	domain := os.Getenv("PLP_NODE_DOMAIN")
	cert, key := os.Getenv("PLP_NODE_CERT"), os.Getenv("PLP_NODE_KEY")
	if domain == "" || cert == "" || key == "" {
		log.Fatal("PLP_NODE_DOMAIN, PLP_NODE_CERT and PLP_NODE_KEY are required")
	}
	path := os.Getenv("PLP_NODE_STATE")
	if path == "" {
		path = "node-state.json"
	}
	manager, err := standalone.NewNode(path, domain, os.Getenv("PLP_XRAY_BINARY"))
	if err != nil {
		log.Fatal(err)
	}
	ports := standalone.NodePorts{
		VLESS:    nodePort("PLP_NODE_VLESS_PORT"),
		Hysteria: nodePort("PLP_NODE_HYSTERIA_PORT"),
	}
	if err := manager.InitializeNodeWithPorts(os.Getenv("PLP_NODE_REALITY_SNI"), os.Getenv("PLP_NODE_REALITY_TARGET"), cert, key, ports); err != nil {
		log.Fatal(err)
	}
	listen := os.Getenv("PLP_NODE_LISTEN")
	if listen == "" {
		listen = ":8443"
	}
	server := &http.Server{
		Addr:              listen,
		Handler:           nodeapi.Handler(manager, token),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      35 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	coreContext, stopCore := context.WithCancel(context.Background())
	defer stopCore()
	coreDone := make(chan struct{})
	go func() {
		defer close(coreDone)
		manager.Run(coreContext)
	}()
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
		}
	}()
	log.Printf("EZ-X node API listening on %s", listen)
	err = server.ListenAndServeTLS(cert, key)
	stop()
	<-shutdownDone
	stopCore()
	<-coreDone
	if !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func nodePort(name string) int {
	value := os.Getenv(name)
	if value == "" {
		return 0
	}
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		log.Fatalf("%s must be a valid port", name)
	}
	return port
}
