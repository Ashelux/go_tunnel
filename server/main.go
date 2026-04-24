package main

import (
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"tunnel-server/api"
	"tunnel-server/config"
	"tunnel-server/proxy"
	"tunnel-server/ws"
)

func main() {
	configPath := flag.String("config", "config.yaml", "path to config file")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	manager := proxy.NewManager(cfg.Proxy.PortRangeStart, cfg.Proxy.PortRangeEnd, cfg.Proxy.PortAssignment)
	adbProxy := proxy.NewADBProxy(manager)

	wsServer := ws.NewServer(cfg, manager)
	wsServer.SetADBProxy(adbProxy)
	if err := wsServer.Start(); err != nil {
		log.Fatalf("Failed to start WebSocket server: %v", err)
	}

	apiServer := api.NewServer(cfg, manager)
	if err := apiServer.Start(); err != nil {
		log.Fatalf("Failed to start API server: %v", err)
	}

	log.Printf("Tunnel server started. WS: %s, API: %s", cfg.Server.WSListen, cfg.Server.APIListen)

	// Wait for interrupt signal
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	log.Println("Shutting down...")
}
