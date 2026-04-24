package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

type ServerConfig struct {
	WSListen   string `yaml:"ws_listen"`
	APIListen  string `yaml:"api_listen"`
	TLSCert    string `yaml:"tls_cert"`
	TLSKey     string `yaml:"tls_key"`
}

type ProxyConfig struct {
	PortRangeStart  int    `yaml:"port_range_start"`
	PortRangeEnd    int    `yaml:"port_range_end"`
	PortAssignment  string `yaml:"port_assignment"`
}

type TunnelConfig struct {
	HeartbeatInterval     int `yaml:"heartbeat_interval"`
	HeartbeatTimeout      int `yaml:"heartbeat_timeout"`
	MaxChannelsPerDevice  int `yaml:"max_channels_per_device"`
	ReadBufferSize        int `yaml:"read_buffer_size"`
	WriteBufferSize       int `yaml:"write_buffer_size"`
}

type Config struct {
	Server ServerConfig `yaml:"server"`
	Proxy  ProxyConfig  `yaml:"proxy"`
	Tunnel TunnelConfig `yaml:"tunnel"`
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config file: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("validate config: %w", err)
	}

	return &cfg, nil
}

func (c *Config) validate() error {
	if c.Server.WSListen == "" {
		c.Server.WSListen = "0.0.0.0:9000"
	}
	if c.Server.APIListen == "" {
		c.Server.APIListen = "0.0.0.0:8080"
	}
	if c.Proxy.PortRangeStart == 0 {
		c.Proxy.PortRangeStart = 10000
	}
	if c.Proxy.PortRangeEnd == 0 {
		c.Proxy.PortRangeEnd = 10999
	}
	if c.Tunnel.HeartbeatInterval == 0 {
		c.Tunnel.HeartbeatInterval = 15
	}
	if c.Tunnel.HeartbeatTimeout == 0 {
		c.Tunnel.HeartbeatTimeout = 45
	}
	if c.Tunnel.MaxChannelsPerDevice == 0 {
		c.Tunnel.MaxChannelsPerDevice = 10
	}
	if c.Tunnel.ReadBufferSize == 0 {
		c.Tunnel.ReadBufferSize = 65536
	}
	if c.Tunnel.WriteBufferSize == 0 {
		c.Tunnel.WriteBufferSize = 65536
	}
	if c.Proxy.PortAssignment == "" {
		c.Proxy.PortAssignment = "dynamic"
	}
	if c.Proxy.PortAssignment != "dynamic" && c.Proxy.PortAssignment != "static" {
		return fmt.Errorf("port_assignment must be 'dynamic' or 'static'")
	}
	if c.Proxy.PortRangeEnd <= c.Proxy.PortRangeStart {
		return fmt.Errorf("port_range_end must be greater than port_range_start")
	}
	return nil
}
