package proxy

import (
	"fmt"
	"log"
	"net"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"tunnel-server/protocol"
)

type ADBProxy struct {
	manager       *Manager
	cfg           interface{}
	listeners     sync.Map // port -> net.Listener
	pendingChans  sync.Map // channelID -> *pendingChannel
	mu            sync.Mutex
}

type pendingChannel struct {
	deviceID   string
	channelID  uint32
	adbConn    net.Conn
	readyChan  chan bool
	errChan    chan error
	createdAt  time.Time
}

func NewADBProxy(manager *Manager) *ADBProxy {
	return &ADBProxy{
		manager: manager,
	}
}

func (p *ADBProxy) StartDeviceListener(session *DeviceSession) {
	port := session.Info.ProxyPort
	addr := fmt.Sprintf("127.0.0.1:%d", port)

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		log.Printf("[%s] failed to start ADB proxy on %s: %v", session.Info.DeviceID, addr, err)
		return
	}

	p.listeners.Store(port, listener)
	log.Printf("[%s] ADB proxy listening on %s", session.Info.DeviceID, addr)

	go func() {
		defer p.listeners.Delete(port)
		for {
			conn, err := listener.Accept()
			if err != nil {
				if session.WSConn != nil {
					// Listener may be closed because device disconnected
					log.Printf("[%s] ADB proxy listener closed on %s", session.Info.DeviceID, addr)
				}
				return
			}
			go p.handleADBConnection(session, conn)
		}
	}()
}

func (p *ADBProxy) StopDeviceListener(session *DeviceSession) {
	if session == nil || session.Info == nil {
		return
	}
	port := session.Info.ProxyPort
	if listener, ok := p.listeners.Load(port); ok {
		listener.(net.Listener).Close()
		p.listeners.Delete(port)
	}
	log.Printf("[%s] ADB proxy stopped on port %d", session.Info.DeviceID, port)
}

func (p *ADBProxy) handleADBConnection(session *DeviceSession, adbConn net.Conn) {
	channelID := session.AllocateChannelID()

	pending := &pendingChannel{
		deviceID:  session.Info.DeviceID,
		channelID: channelID,
		adbConn:   adbConn,
		readyChan: make(chan bool, 1),
		errChan:   make(chan error, 1),
		createdAt: time.Now(),
	}

	p.pendingChans.Store(channelID, pending)
	defer p.pendingChans.Delete(channelID)

	// Send OPEN_CHANNEL to phone
	msg := &protocol.Message{
		MsgType:   protocol.MsgOpenChannel,
		ChannelID: channelID,
	}
	if err := session.WSConn.WriteMessage(websocket.BinaryMessage, msg.Encode()); err != nil {
		log.Printf("[%s] failed to send OPEN_CHANNEL %d: %v", session.Info.DeviceID, channelID, err)
		adbConn.Close()
		return
	}

	// Wait for CHANNEL_READY or CHANNEL_ERROR or timeout
	select {
	case ready := <-pending.readyChan:
		if !ready {
			adbConn.Close()
			return
		}
	case err := <-pending.errChan:
		log.Printf("[%s] channel %d error: %v", session.Info.DeviceID, channelID, err)
		adbConn.Close()
		return
	case <-time.After(3 * time.Second):
		log.Printf("[%s] channel %d open timeout", session.Info.DeviceID, channelID)
		// Send CHANNEL_CLOSE to phone
		closeMsg := &protocol.Message{
			MsgType:   protocol.MsgChannelClose,
			ChannelID: channelID,
		}
		session.WSConn.WriteMessage(websocket.BinaryMessage, closeMsg.Encode())
		adbConn.Close()
		return
	}

	// Channel is ready, start bridge
	bridge := NewChannelBridge(channelID, session, adbConn, func() {
		session.RemoveChannel(channelID)
	})
	session.AddChannel(channelID, bridge)
	bridge.Start()

	log.Printf("[%s] channel %d bridged", session.Info.DeviceID, channelID)
}

func (p *ADBProxy) NotifyChannelReady(deviceID string, channelID uint32) {
	if pending, ok := p.pendingChans.Load(channelID); ok {
		pc := pending.(*pendingChannel)
		if pc.deviceID == deviceID {
			select {
			case pc.readyChan <- true:
			default:
			}
		}
	}
}

func (p *ADBProxy) NotifyChannelError(deviceID string, channelID uint32, err error) {
	if pending, ok := p.pendingChans.Load(channelID); ok {
		pc := pending.(*pendingChannel)
		if pc.deviceID == deviceID {
			select {
			case pc.errChan <- err:
			default:
			}
		}
	}
}

func (p *ADBProxy) NotifyChannelClose(deviceID string, channelID uint32) {
	// If there's a pending channel, signal error
	if pending, ok := p.pendingChans.Load(channelID); ok {
		pc := pending.(*pendingChannel)
		if pc.deviceID == deviceID {
			select {
			case pc.readyChan <- false:
			default:
			}
		}
	}

	// Close active bridge if exists
	session := p.manager.GetDevice(deviceID)
	if session != nil {
		ch := session.GetChannel(channelID)
		if ch != nil {
			ch.Close()
			session.RemoveChannel(channelID)
		}
	}
}
