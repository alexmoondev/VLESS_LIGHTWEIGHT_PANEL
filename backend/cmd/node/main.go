package main

import (
	"context"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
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
	inboundPorts := standalone.NodePorts{
		VLESS:    nodePort("PLP_NODE_VLESS_PORT"),
		Hysteria: nodePort("PLP_NODE_HYSTERIA_PORT"),
	}
	if err := manager.InitializeNodeWithPorts(os.Getenv("PLP_NODE_REALITY_SNI"), os.Getenv("PLP_NODE_REALITY_TARGET"), cert, key, inboundPorts); err != nil {
		log.Fatal(err)
	}
	listen := os.Getenv("PLP_NODE_LISTEN")
	if listen == "" {
		listen = ":8443"
	}
	keyPair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{
		Addr:              listen,
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{keyPair}},
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      35 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ports, err := nodeapi.OpenPorts(listen, filepath.Join(filepath.Dir(path), "api-port"), func(listener net.Listener) {
		log.Printf("EZ-X node API listening on %s", listener.Addr())
		go func() {
			if err := server.ServeTLS(listener, "", ""); err != nil && !errors.Is(err, net.ErrClosed) && !errors.Is(err, http.ErrServerClosed) {
				log.Printf("node API listener stopped: %v", err)
			}
		}()
	})
	if err != nil {
		log.Fatal(err)
	}
	server.Handler = nodeapi.HandlerWithPorts(manager, token, ports)
	ports.Serve()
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
	<-shutdownDone
	stopCore()
	<-coreDone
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
