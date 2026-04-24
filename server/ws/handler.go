package ws

import (
	"fmt"
	"log"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"tunnel-server/config"
	"tunnel-server/protocol"
	"tunnel-server/proxy"
)

type Handler struct {
	conn       *proxy.SafeWebSocket
	manager    *proxy.Manager
	adbProxy   *proxy.ADBProxy
	cfg        *config.Config
	deviceID   string
	remoteAddr string
	session    *proxy.DeviceSession
	closed     int32
	lastHB     time.Time
}

func NewHandler(conn *proxy.SafeWebSocket, manager *proxy.Manager, adbProxy *proxy.ADBProxy, cfg *config.Config, deviceID, remoteAddr string) *Handler {
	return &Handler{
		conn:       conn,
		manager:    manager,
		adbProxy:   adbProxy,
		cfg:        cfg,
		deviceID:   deviceID,
		remoteAddr: remoteAddr,
		lastHB:     time.Now(),
	}
}

func (h *Handler) Run() {
	defer h.cleanup()

	// Wait for REGISTER message with timeout
	h.conn.UnderlyingConn().SetReadDeadline(time.Now().Add(5 * time.Second))
	msgType, data, err := h.conn.ReadMessage()
	if err != nil {
		log.Printf("[%s] failed to read register message: %v", h.deviceID, err)
		return
	}
	if msgType != websocket.BinaryMessage {
		log.Printf("[%s] expected binary message for register", h.deviceID)
		return
	}

	msg, err := protocol.DecodeMessage(data)
	if err != nil {
		log.Printf("[%s] failed to decode register message: %v", h.deviceID, err)
		return
	}
	if msg.MsgType != protocol.MsgRegister {
		log.Printf("[%s] expected REGISTER message, got 0x%02x", h.deviceID, msg.MsgType)
		return
	}

	regPayload, err := protocol.DecodeRegisterPayload(msg.Payload)
	if err != nil {
		log.Printf("[%s] failed to decode register payload: %v", h.deviceID, err)
		return
	}

	// Validate device_id consistency
	if regPayload.DeviceID != "" && regPayload.DeviceID != h.deviceID {
		h.deviceID = regPayload.DeviceID
	}

	info := &proxy.DeviceInfo{
		DeviceID:       h.deviceID,
		Model:          regPayload.Model,
		AndroidVersion: regPayload.AndroidVersion,
		AppVersion:     regPayload.AppVersion,
		RemoteAddr:     h.remoteAddr,
	}

	session, err := h.manager.RegisterDevice(h.deviceID, info, h.conn)
	if err != nil {
		log.Printf("[%s] failed to register device: %v", h.deviceID, err)
		ack := &protocol.Message{
			MsgType: protocol.MsgRegisterAck,
			Payload: (&protocol.RegisterAckPayload{Status: "error: " + err.Error()}).Encode(),
		}
		h.conn.WriteMessage(websocket.BinaryMessage, ack.Encode())
		return
	}
	h.session = session

	// Start ADB proxy for this device
	if h.adbProxy != nil {
		h.adbProxy.StartDeviceListener(session)
	}

	// Send REGISTER_ACK
	ack := &protocol.Message{
		MsgType: protocol.MsgRegisterAck,
		Payload: (&protocol.RegisterAckPayload{
			Status:       "ok",
			AssignedPort: session.Info.ProxyPort,
		}).Encode(),
	}
	if err := h.conn.WriteMessage(websocket.BinaryMessage, ack.Encode()); err != nil {
		log.Printf("[%s] failed to send register ack: %v", h.deviceID, err)
		return
	}

	log.Printf("[%s] registered, proxy port=%d", h.deviceID, session.Info.ProxyPort)

	// Clear read deadline
	h.conn.UnderlyingConn().SetReadDeadline(time.Time{})

	// Start heartbeat monitor
	go h.heartbeatMonitor()

	// Message loop
	for {
		msgType, data, err := h.conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				log.Printf("[%s] websocket read error: %v", h.deviceID, err)
			}
			return
		}
		if msgType != websocket.BinaryMessage {
			continue
		}

		msg, err := protocol.DecodeMessage(data)
		if err != nil {
			log.Printf("[%s] decode error: %v", h.deviceID, err)
			continue
		}

		h.lastHB = time.Now()

		switch msg.MsgType {
		case protocol.MsgHeartbeat:
			h.handleHeartbeat()
		case protocol.MsgHeartbeatAck:
			// Just update last heartbeat time
		case protocol.MsgChannelReady:
			h.handleChannelReady(msg.ChannelID)
		case protocol.MsgChannelData:
			h.handleChannelData(msg.ChannelID, msg.Payload)
		case protocol.MsgChannelClose:
			h.handleChannelClose(msg.ChannelID)
		case protocol.MsgChannelError:
			h.handleChannelError(msg.ChannelID, msg.Payload)
		default:
			log.Printf("[%s] unknown message type: 0x%02x", h.deviceID, msg.MsgType)
		}
	}
}

func (h *Handler) handleHeartbeat() {
	ack := &protocol.Message{MsgType: protocol.MsgHeartbeatAck}
	h.conn.WriteMessage(websocket.BinaryMessage, ack.Encode())
}

func (h *Handler) handleChannelReady(channelID uint32) {
	if h.adbProxy != nil {
		h.adbProxy.NotifyChannelReady(h.deviceID, channelID)
	}
}

func (h *Handler) handleChannelData(channelID uint32, data []byte) {
	ch := h.session.GetChannel(channelID)
	if ch == nil {
		log.Printf("[%s] channel %d not found for data", h.deviceID, channelID)
		return
	}
	if err := ch.WriteToADB(data); err != nil {
		log.Printf("[%s] failed to write to ADB channel %d: %v", h.deviceID, channelID, err)
		ch.Close()
		h.session.RemoveChannel(channelID)
	}
}

func (h *Handler) handleChannelClose(channelID uint32) {
	ch := h.session.GetChannel(channelID)
	if ch != nil {
		ch.Close()
	}
	h.session.RemoveChannel(channelID)
	if h.adbProxy != nil {
		h.adbProxy.NotifyChannelClose(h.deviceID, channelID)
	}
}

func (h *Handler) handleChannelError(channelID uint32, payload []byte) {
	log.Printf("[%s] channel %d error: %s", h.deviceID, channelID, string(payload))
	if h.adbProxy != nil {
		h.adbProxy.NotifyChannelError(h.deviceID, channelID, fmt.Errorf("%s", string(payload)))
	}
}

func (h *Handler) heartbeatMonitor() {
	ticker := time.NewTicker(time.Duration(h.cfg.Tunnel.HeartbeatInterval) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			if atomic.LoadInt32(&h.closed) == 1 {
				return
			}
			timeout := time.Duration(h.cfg.Tunnel.HeartbeatTimeout) * time.Second
			if time.Since(h.lastHB) > timeout {
				log.Printf("[%s] heartbeat timeout, disconnecting", h.deviceID)
				h.conn.Close()
				return
			}
		}
	}
}

func (h *Handler) cleanup() {
	if atomic.CompareAndSwapInt32(&h.closed, 0, 1) {
		log.Printf("[%s] connection closed, cleaning up", h.deviceID)
		h.manager.UnregisterDevice(h.deviceID)
		if h.adbProxy != nil {
			h.adbProxy.StopDeviceListener(h.session)
		}
		h.conn.Close()
	}
}
