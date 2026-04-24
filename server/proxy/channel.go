package proxy

import (
	"io"
	"net"
	"sync"

	"github.com/gorilla/websocket"
	"tunnel-server/protocol"
)

type ChannelBridge struct {
	ChannelID uint32
	Session   *DeviceSession
	ADBConn   net.Conn
	mu        sync.Mutex
	closed    bool
	onClose   func()
}

func NewChannelBridge(channelID uint32, session *DeviceSession, adbConn net.Conn, onClose func()) *ChannelBridge {
	return &ChannelBridge{
		ChannelID: channelID,
		Session:   session,
		ADBConn:   adbConn,
		onClose:   onClose,
	}
}

func (b *ChannelBridge) Start() {
	go b.readFromADB()
}

func (b *ChannelBridge) readFromADB() {
	buf := make([]byte, 65536)
	for {
		n, err := b.ADBConn.Read(buf)
		if err != nil {
			if err != io.EOF {
				// log error
			}
			b.Close()
			return
		}
		if n > 0 {
			msg := &protocol.Message{
				MsgType:   protocol.MsgChannelData,
				ChannelID: b.ChannelID,
				Payload:   append([]byte(nil), buf[:n]...),
			}
			b.writeWS(msg.Encode())
		}
	}
}

func (b *ChannelBridge) WriteToADB(data []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil
	}
	_, err := b.ADBConn.Write(data)
	return err
}

func (b *ChannelBridge) writeWS(data []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || b.Session == nil || b.Session.WSConn == nil {
		return
	}
	b.Session.WSConn.WriteMessage(websocket.BinaryMessage, data)
}

func (b *ChannelBridge) Close() {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	if b.ADBConn != nil {
		b.ADBConn.Close()
	}
	b.mu.Unlock()

	// Send channel close to phone
	if b.Session != nil && b.Session.WSConn != nil {
		msg := &protocol.Message{
			MsgType:   protocol.MsgChannelClose,
			ChannelID: b.ChannelID,
		}
		b.Session.WSConn.WriteMessage(websocket.BinaryMessage, msg.Encode())
	}

	if b.onClose != nil {
		b.onClose()
	}
}

func (b *ChannelBridge) IsClosed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.closed
}

// SafeWebSocket wraps a websocket.Conn with a mutex for concurrent writes
type SafeWebSocket struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func NewSafeWebSocket(conn *websocket.Conn) *SafeWebSocket {
	return &SafeWebSocket{conn: conn}
}

func (s *SafeWebSocket) WriteMessage(messageType int, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conn.WriteMessage(messageType, data)
}

func (s *SafeWebSocket) ReadMessage() (messageType int, p []byte, err error) {
	return s.conn.ReadMessage()
}

func (s *SafeWebSocket) Close() error {
	return s.conn.Close()
}

func (s *SafeWebSocket) UnderlyingConn() *websocket.Conn {
	return s.conn
}
