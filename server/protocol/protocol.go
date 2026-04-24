package protocol

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
)

const (
	MsgRegister     byte = 0x01
	MsgRegisterAck  byte = 0x02
	MsgHeartbeat    byte = 0x03
	MsgHeartbeatAck byte = 0x04
	MsgOpenChannel  byte = 0x10
	MsgChannelReady byte = 0x11
	MsgChannelData  byte = 0x12
	MsgChannelClose byte = 0x13
	MsgChannelError byte = 0x14
)

type Message struct {
	MsgType   byte
	ChannelID uint32
	Payload   []byte
}

func (m *Message) Encode() []byte {
	buf := make([]byte, 9+len(m.Payload))
	buf[0] = m.MsgType
	binary.BigEndian.PutUint32(buf[1:5], m.ChannelID)
	binary.BigEndian.PutUint32(buf[5:9], uint32(len(m.Payload)))
	copy(buf[9:], m.Payload)
	return buf
}

func DecodeMessage(data []byte) (*Message, error) {
	if len(data) < 9 {
		return nil, fmt.Errorf("message too short: %d bytes", len(data))
	}
	msgType := data[0]
	channelID := binary.BigEndian.Uint32(data[1:5])
	payloadLen := binary.BigEndian.Uint32(data[5:9])
	if uint32(len(data)) < 9+payloadLen {
		return nil, fmt.Errorf("incomplete message: expected %d bytes, got %d", 9+payloadLen, len(data))
	}
	return &Message{
		MsgType:   msgType,
		ChannelID: channelID,
		Payload:   data[9 : 9+payloadLen],
	}, nil
}

type RegisterPayload struct {
	DeviceID       string `json:"device_id"`
	Model          string `json:"model"`
	AndroidVersion string `json:"android_version"`
	AppVersion     string `json:"app_version"`
}

func (r *RegisterPayload) Encode() []byte {
	b, _ := json.Marshal(r)
	return b
}

func DecodeRegisterPayload(data []byte) (*RegisterPayload, error) {
	var r RegisterPayload
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

type RegisterAckPayload struct {
	Status       string `json:"status"`
	AssignedPort int    `json:"assigned_port"`
}

func (r *RegisterAckPayload) Encode() []byte {
	b, _ := json.Marshal(r)
	return b
}

func DecodeRegisterAckPayload(data []byte) (*RegisterAckPayload, error) {
	var r RegisterAckPayload
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

func EncodeMessages(msgs []*Message) []byte {
	var buf bytes.Buffer
	for _, m := range msgs {
		buf.Write(m.Encode())
	}
	return buf.Bytes()
}
