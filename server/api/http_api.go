package api

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"tunnel-server/config"
	"tunnel-server/proxy"
)

type Server struct {
	cfg     *config.Config
	manager *proxy.Manager
	startAt time.Time
}

func NewServer(cfg *config.Config, manager *proxy.Manager) *Server {
	return &Server{
		cfg:     cfg,
		manager: manager,
		startAt: time.Now().UTC(),
	}
}

func (s *Server) Start() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/devices", s.handleDevices)
	mux.HandleFunc("/api/devices/", s.handleDeviceDetail)
	mux.HandleFunc("/api/stats", s.handleStats)

	addr := s.cfg.Server.APIListen
	go func() {
		log.Printf("API server starting on %s", addr)
		if err := http.ListenAndServe(addr, mux); err != nil {
			log.Fatalf("API server error: %v", err)
		}
	}()
	return nil
}

func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	devices := s.manager.GetAllDevices()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(devices)
}

func (s *Server) handleDeviceDetail(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/devices/")
	if path == "" {
		http.Error(w, "missing device_id", http.StatusBadRequest)
		return
	}

	parts := strings.SplitN(path, "/", 2)
	deviceID := parts[0]

	if r.Method == http.MethodGet {
		s.handleGetDevice(w, r, deviceID)
	} else if r.Method == http.MethodDelete {
		s.handleDeleteDevice(w, r, deviceID)
	} else if r.Method == http.MethodPost && len(parts) == 2 && parts[1] == "adb" {
		s.handleADBCommand(w, r, deviceID)
	} else {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleGetDevice(w http.ResponseWriter, r *http.Request, deviceID string) {
	session := s.manager.GetDevice(deviceID)
	if session == nil {
		http.Error(w, "device not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(session.Info)
}

func (s *Server) handleDeleteDevice(w http.ResponseWriter, r *http.Request, deviceID string) {
	session := s.manager.GetDevice(deviceID)
	if session == nil {
		http.Error(w, "device not found", http.StatusNotFound)
		return
	}

	// Close websocket connection to trigger cleanup
	if session.WSConn != nil {
		session.WSConn.Close()
	}
	s.manager.UnregisterDevice(deviceID)

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	stats := map[string]interface{}{
		"total_devices":         s.manager.DeviceCount(),
		"total_active_channels": s.manager.ActiveChannelCount(),
		"port_range":            fmt.Sprintf("%d-%d", s.cfg.Proxy.PortRangeStart, s.cfg.Proxy.PortRangeEnd),
		"ports_used":            s.manager.DeviceCount(),
		"uptime_seconds":        int(time.Since(s.startAt).Seconds()),
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(stats)
}

func (s *Server) handleADBCommand(w http.ResponseWriter, r *http.Request, deviceID string) {
	var req struct {
		Command string `json:"command"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}

	session := s.manager.GetDevice(deviceID)
	if session == nil {
		http.Error(w, "device not found", http.StatusNotFound)
		return
	}

	// Connect to the proxy port
	addr := fmt.Sprintf("127.0.0.1:%d", session.Info.ProxyPort)
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to connect to ADB proxy: %v", err), http.StatusServiceUnavailable)
		return
	}
	defer conn.Close()

	// Send the ADB command using ADB protocol
	// For simplicity, we use the adb command-line tool to connect and execute
	// This is a convenience API, not the primary data path
	result, err := s.executeADBCommand(addr, req.Command)
	if err != nil {
		http.Error(w, fmt.Sprintf("adb command failed: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"output": result})
}

func (s *Server) executeADBCommand(addr, command string) (string, error) {
	// For this API, we shell out to the local adb binary
	// In production, you might want to use go-adb or implement the ADB protocol directly
	// But for a convenience endpoint, exec is fine
	cmd := exec.Command("adb", "-s", addr, "shell", command)
	out, err := cmd.CombinedOutput()
	return string(out), err
}
