package proxy

import (
	"fmt"
	"hash/fnv"
	"sync"
	"sync/atomic"
	"time"
)

type DeviceInfo struct {
	DeviceID       string
	Model          string
	AndroidVersion string
	AppVersion     string
	ProxyPort      int
	ConnectedAt    time.Time
	LastHeartbeat  time.Time
	ActiveChannels int
	RemoteAddr     string
}

type DeviceSession struct {
	Info       *DeviceInfo
	WSConn     WSConn
	Channels   map[uint32]*ChannelBridge
	mu         sync.RWMutex
	nextChanID uint32
}

func (s *DeviceSession) AllocateChannelID() uint32 {
	return atomic.AddUint32(&s.nextChanID, 1)
}

func (s *DeviceSession) AddChannel(id uint32, ch *ChannelBridge) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Channels[id] = ch
	s.Info.ActiveChannels = len(s.Channels)
}

func (s *DeviceSession) RemoveChannel(id uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ch, ok := s.Channels[id]; ok {
		ch.Close()
		delete(s.Channels, id)
	}
	s.Info.ActiveChannels = len(s.Channels)
}

func (s *DeviceSession) GetChannel(id uint32) *ChannelBridge {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.Channels[id]
}

func (s *DeviceSession) CloseAllChannels() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ch := range s.Channels {
		ch.Close()
	}
	s.Channels = make(map[uint32]*ChannelBridge)
	s.Info.ActiveChannels = 0
}

type Manager struct {
	devices      sync.Map // deviceID -> *DeviceSession
	ports        sync.Map // port -> deviceID
	nextPort     int32
	portStart    int
	portEnd      int
	assignment   string
	mu           sync.Mutex
}

type WSConn interface {
	WriteMessage(messageType int, data []byte) error
	Close() error
}

func NewManager(portStart, portEnd int, assignment string) *Manager {
	return &Manager{
		portStart:  portStart,
		portEnd:    portEnd,
		assignment: assignment,
		nextPort:   int32(portStart - 1),
	}
}

func (m *Manager) RegisterDevice(deviceID string, info *DeviceInfo, conn WSConn) (*DeviceSession, error) {
	port, err := m.allocatePort(deviceID)
	if err != nil {
		return nil, err
	}

	info.ProxyPort = port
	info.ConnectedAt = time.Now().UTC()
	info.LastHeartbeat = time.Now().UTC()

	session := &DeviceSession{
		Info:     info,
		WSConn:   conn,
		Channels: make(map[uint32]*ChannelBridge),
	}

	// Kick old connection if exists
	if oldSession, loaded := m.devices.LoadOrStore(deviceID, session); loaded {
		if old, ok := oldSession.(*DeviceSession); ok {
			old.CloseAllChannels()
			if old.WSConn != nil {
				old.WSConn.Close()
			}
			m.ports.Delete(old.Info.ProxyPort)
		}
		m.devices.Store(deviceID, session)
	}

	m.ports.Store(port, deviceID)
	return session, nil
}

func (m *Manager) UnregisterDevice(deviceID string) {
	session, ok := m.devices.Load(deviceID)
	if !ok {
		return
	}
	s := session.(*DeviceSession)
	s.CloseAllChannels()
	m.devices.Delete(deviceID)
	m.ports.Delete(s.Info.ProxyPort)
}

func (m *Manager) GetDevice(deviceID string) *DeviceSession {
	session, ok := m.devices.Load(deviceID)
	if !ok {
		return nil
	}
	return session.(*DeviceSession)
}

func (m *Manager) GetDeviceByPort(port int) *DeviceSession {
	deviceID, ok := m.ports.Load(port)
	if !ok {
		return nil
	}
	return m.GetDevice(deviceID.(string))
}

func (m *Manager) GetAllDevices() []*DeviceInfo {
	var list []*DeviceInfo
	m.devices.Range(func(key, value interface{}) bool {
		session := value.(*DeviceSession)
		session.mu.RLock()
		info := *session.Info
		session.mu.RUnlock()
		list = append(list, &info)
		return true
	})
	return list
}

func (m *Manager) DeviceCount() int {
	count := 0
	m.devices.Range(func(key, value interface{}) bool {
		count++
		return true
	})
	return count
}

func (m *Manager) ActiveChannelCount() int {
	total := 0
	m.devices.Range(func(key, value interface{}) bool {
		session := value.(*DeviceSession)
		session.mu.RLock()
		total += len(session.Channels)
		session.mu.RUnlock()
		return true
	})
	return total
}

func (m *Manager) allocatePort(deviceID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.assignment == "static" {
		h := fnv.New32a()
		h.Write([]byte(deviceID))
		rangeSize := m.portEnd - m.portStart + 1
		port := m.portStart + int(h.Sum32())%rangeSize
		// Check if port is already in use by another device
		if _, loaded := m.ports.Load(port); loaded {
			// Fall through to dynamic allocation for collision
		} else {
			return port, nil
		}
	}

	// Dynamic allocation
	startPort := int(m.nextPort) + 1
	for port := startPort; port <= m.portEnd; port++ {
		if _, loaded := m.ports.Load(port); !loaded {
			m.nextPort = int32(port)
			return port, nil
		}
	}
	for port := m.portStart; port < startPort; port++ {
		if _, loaded := m.ports.Load(port); !loaded {
			m.nextPort = int32(port)
			return port, nil
		}
	}
	return 0, fmt.Errorf("no available ports in range %d-%d", m.portStart, m.portEnd)
}
