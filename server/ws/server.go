package ws

import (
	"log"
	"net/http"
	"sync"

	"github.com/gorilla/websocket"
	"tunnel-server/config"
	"tunnel-server/proxy"
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
	ReadBufferSize:  65536,
	WriteBufferSize: 65536,
}

type Server struct {
	cfg     *config.Config
	manager *proxy.Manager
	proxy   *proxy.ADBProxy
	mu      sync.RWMutex
}

func NewServer(cfg *config.Config, manager *proxy.Manager) *Server {
	return &Server{
		cfg:     cfg,
		manager: manager,
	}
}

func (s *Server) SetADBProxy(p *proxy.ADBProxy) {
	s.proxy = p
}

func (s *Server) Start() error {
	http.HandleFunc("/tunnel", s.handleTunnel)
	addr := s.cfg.Server.WSListen
	log.Printf("WebSocket server starting on %s", addr)
	go func() {
		if s.cfg.Server.TLSCert != "" && s.cfg.Server.TLSKey != "" {
			if err := http.ListenAndServeTLS(addr, s.cfg.Server.TLSCert, s.cfg.Server.TLSKey, nil); err != nil {
				log.Fatalf("WebSocket TLS server error: %v", err)
			}
		} else {
			log.Printf("WARNING: WebSocket server running without TLS")
			if err := http.ListenAndServe(addr, nil); err != nil {
				log.Fatalf("WebSocket server error: %v", err)
			}
		}
	}()
	return nil
}

func (s *Server) handleTunnel(w http.ResponseWriter, r *http.Request) {
	deviceID := r.Header.Get("X-Device-Id")
	if deviceID == "" {
		http.Error(w, "missing X-Device-Id header", http.StatusBadRequest)
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("websocket upgrade failed: %v", err)
		return
	}

	safeConn := proxy.NewSafeWebSocket(conn)
	handler := NewHandler(safeConn, s.manager, s.proxy, s.cfg, deviceID, r.RemoteAddr)
	handler.Run()
}
