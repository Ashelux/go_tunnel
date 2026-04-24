# ADB Reverse Tunnel System — 开发规范文档

## 项目概述

开发一套 **非 VPN、非 Root** 的手机群控隧道系统，包含 Android 客户端 App 和 Linux 服务器端两个组件。手机端 App 通过标准 Java/Kotlin Socket API 主动建立 WebSocket 连接到服务器，服务器通过此连接反向操控手机 ADB，实现跨网络的端口暴露和大流量数据传输（主要场景：截图/图片回传）。

### 核心约束（不可违反）

- Android 端 **禁止使用 VpnService API**，不能创建 tun 接口，App 不能触发系统 VPN 图标，业务 App 通过 `NetworkCapabilities.TRANSPORT_VPN` 检测不到 VPN 存在
- Android 端 **不依赖 Root 权限**，不在 `/data/local/tmp` 执行二进制文件，所有逻辑在标准 APK 内完成
- 手机通过 `adb tcpip 5555` 开启 ADB TCP 模式（此步骤由外部完成，App 不负责）
- 每台手机连接不同 WiFi、处于不同网段，App 需要在各种网络环境下稳定工作
- 系统需支持同时管理 **200+ 台手机**

---

## 系统架构

```
┌─────────────────────────────────────────────────────────┐
│                     控制服务器 (Linux)                     │
│                                                         │
│  ┌─────────────┐  ┌──────────────┐  ┌───────────────┐  │
│  │ WebSocket   │  │  ADB Proxy   │  │  管理 API     │  │
│  │ Server      │  │  TCP Server  │  │  HTTP Server  │  │
│  │ :9000       │  │  :10000-     │  │  :8080        │  │
│  │             │  │  :10999      │  │               │  │
│  └──────┬──────┘  └──────┬───────┘  └───────────────┘  │
│         │                │                              │
│         └────────┬───────┘                              │
│                  │                                      │
│         ┌────────▼────────┐                             │
│         │  连接管理器       │                             │
│         │  ConnectionPool │                             │
│         └────────┬────────┘                             │
└──────────────────│──────────────────────────────────────┘
                   │ WebSocket (wss://)
                   │ 手机主动外连，穿透 NAT
       ┌───────────┼───────────┐
       │           │           │
  ┌────▼───┐  ┌────▼───┐  ┌───▼────┐
  │ Phone1 │  │ Phone2 │  │ PhoneN │
  │ App    │  │ App    │  │ App    │
  │        │  │        │  │        │
  │ ADB    │  │ ADB    │  │ ADB    │
  │:5555   │  │:5555   │  │:5555   │
  └────────┘  └────────┘  └────────┘
```

**数据流（服务器操作手机 ADB 示例）：**

1. 运维人员在服务器执行 `adb connect 127.0.0.1:10042`（10042 是 Phone42 的映射端口）
2. 服务器 ADB Proxy 接受此 TCP 连接，查表得知 10042 → Phone42
3. 服务器通过 WebSocket 向 Phone42 发送 "OpenChannel" 指令
4. Phone42 App 收到指令，在本地建立到 `127.0.0.1:5555` 的 TCP 连接
5. 双向桥接：ADB TCP ↔ WebSocket Channel ↔ Phone 本地 ADB

---

## 模块一：Android 客户端 App

### 技术栈

- 语言：Kotlin
- 最低 SDK：API 26 (Android 8.0)
- 目标 SDK：API 34
- WebSocket 库：OkHttp（成熟稳定，支持自动 ping/pong 和重连）
- 构建工具：Gradle (Kotlin DSL)
- 无第三方 UI 框架依赖，界面极简

### 项目结构

```
app/src/main/java/com/tunnel/adb/
├── TunnelApplication.kt          # Application 类
├── MainActivity.kt               # 极简 UI：显示连接状态、设备 ID
├── service/
│   ├── TunnelService.kt          # 前台服务，生命周期管理
│   └── BootReceiver.kt          # 开机自启广播接收器
├── tunnel/
│   ├── WebSocketManager.kt      # WebSocket 连接管理（连接/重连/心跳）
│   ├── ChannelMultiplexer.kt    # 多路复用器：单 WebSocket 连接上管理多条虚拟通道
│   ├── LocalBridge.kt           # 本地 TCP 桥接：连接 127.0.0.1:5555 并转发数据
│   └── Protocol.kt              # 二进制协议定义
├── config/
│   ├── TunnelConfig.kt          # 配置管理（服务器地址、设备 ID 等）
│   └── ConfigReceiver.kt       # 通过 ADB broadcast 接收配置
└── util/
    ├── DeviceInfo.kt             # 设备信息采集
    └── Logger.kt                 # 日志工具
```

### 二进制通信协议

WebSocket 使用 **Binary 帧**传输，不使用 Text 帧。每个帧的格式：

```
┌───────────┬──────────┬──────────┬───────────────┐
│ msg_type  │ channel  │ payload  │ payload       │
│ (1 byte)  │ _id      │ _length  │ (variable)    │
│           │ (4 bytes)│ (4 bytes)│               │
└───────────┴──────────┴──────────┴───────────────┘
```

**msg_type 定义：**

| 值   | 名称            | 方向         | 说明 |
|------|----------------|-------------|------|
| 0x01 | REGISTER       | Phone→Server | 手机上线注册，payload 为 JSON：`{"device_id":"xxx","model":"xxx","android_version":"xx","app_version":"1.0"}` |
| 0x02 | REGISTER_ACK   | Server→Phone | 注册确认，payload 为 JSON：`{"status":"ok","assigned_port":10042}` |
| 0x03 | HEARTBEAT      | 双向         | 心跳包，payload 为空 |
| 0x04 | HEARTBEAT_ACK  | 双向         | 心跳响应 |
| 0x10 | OPEN_CHANNEL   | Server→Phone | 请求手机打开一条到本地 ADB 的通道，channel_id 由服务器分配 |
| 0x11 | CHANNEL_READY  | Phone→Server | 通道已建立，可以传输数据 |
| 0x12 | CHANNEL_DATA   | 双向         | 通道数据传输，payload 为原始 TCP 数据 |
| 0x13 | CHANNEL_CLOSE  | 双向         | 关闭通道 |
| 0x14 | CHANNEL_ERROR  | Phone→Server | 通道建立失败（如 ADB 端口未开启） |

### WebSocketManager.kt 要求

```
核心职责：管理与服务器的 WebSocket 连接

连接策略：
- 使用 OkHttp WebSocket，连接地址从 TunnelConfig 读取
- URL 格式：wss://<server_host>:9000/tunnel
- 连接时在 Header 中携带 X-Device-Id
- 连接成功后立即发送 REGISTER 消息

重连策略：
- 连接断开后立即开始重连
- 重连间隔使用指数退避：1s → 2s → 4s → 8s → 16s → 30s（上限）
- 加入随机抖动（±20%），避免大量手机同时重连造成服务器压力
- 网络状态变化时（WiFi 切换）立即触发重连，不等待退避

心跳机制：
- 每 15 秒发送 HEARTBEAT
- 若 45 秒内未收到 HEARTBEAT_ACK 或任何消息，判定连接死亡，触发重连
- OkHttp 自身的 ping/pong 也启用，间隔 30 秒，作为二级保活

线程模型：
- WebSocket 回调在 OkHttp 线程，收到消息后分发到 ChannelMultiplexer
- 发送操作通过线程安全队列，由单独的发送协程处理
- 禁止在 WebSocket 回调中做阻塞操作
```

### ChannelMultiplexer.kt 要求

```
核心职责：在单条 WebSocket 连接上管理多条虚拟数据通道

数据结构：
- ConcurrentHashMap<Int, LocalBridge> 管理 channelId → Bridge 映射
- 每个 channel 对应一条独立的 ADB TCP 连接

收到 OPEN_CHANNEL 时：
1. 提取 channel_id
2. 创建 LocalBridge 实例，连接 127.0.0.1:5555
3. 连接成功 → 回复 CHANNEL_READY
4. 连接失败 → 回复 CHANNEL_ERROR
5. 将 bridge 加入 map

收到 CHANNEL_DATA 时：
1. 根据 channel_id 查找对应 LocalBridge
2. 将 payload 写入该 bridge 的本地 Socket 输出流
3. 找不到 bridge → 回复 CHANNEL_CLOSE

收到 CHANNEL_CLOSE 时：
1. 关闭对应 LocalBridge 的本地 Socket
2. 从 map 中移除

通道上限：
- 同时最多 10 条活跃通道（防止资源耗尽）
- 超过上限时回复 CHANNEL_ERROR

整条 WebSocket 断开时：
- 关闭所有活跃 LocalBridge
- 清空 map
```

### LocalBridge.kt 要求

```
核心职责：桥接一条虚拟通道与本地 ADB Socket

初始化：
- 创建 TCP Socket 连接 127.0.0.1:5555
- 设置 Socket 参数：
  - tcpNoDelay = true（降低延迟）
  - sendBufferSize = 256 * 1024
  - receiveBufferSize = 256 * 1024
  - soTimeout = 60000（60秒无数据自动关闭）

本地 → 远端（读本地 ADB，发到 WebSocket）：
- 启动独立协程，循环读取本地 Socket
- 读取缓冲区大小 64KB
- 读到数据后封装为 CHANNEL_DATA 消息，通过 WebSocketManager 发送
- Socket 关闭或异常时，发送 CHANNEL_CLOSE，清理资源

远端 → 本地（WebSocket 收到数据，写到本地 ADB）：
- 提供 write(data: ByteArray) 方法
- 直接写入本地 Socket 输出流
- 写入异常时关闭通道

资源清理：
- close() 方法关闭本地 Socket，停止读取协程
- 保证幂等，多次调用不异常
```

### TunnelService.kt 要求

```
核心职责：Android 前台服务，保持 App 存活

启动方式：
- startForegroundService() 启动
- 创建低优先级通知渠道 "tunnel_channel"
- 通知内容显示连接状态和设备 ID

生命周期：
- onCreate: 初始化 WebSocketManager
- onStartCommand: 启动 WebSocket 连接，返回 START_STICKY
- onDestroy: 断开 WebSocket，清理资源

保活策略：
- 前台服务 + START_STICKY
- 注册 BootReceiver 开机自启
- 注册 ACTION_USER_PRESENT 广播，解锁屏幕时检查连接状态
- WorkManager 定期检查（每 15 分钟）服务是否存活，不存活则重启

电池优化：
- 引导用户关闭电池优化（提供跳转到系统设置的按钮）
- 通过 ADB 命令可以批量设置：
  adb shell dumpsys deviceidle whitelist +com.tunnel.adb
```

### ConfigReceiver.kt 要求

```
核心职责：通过 ADB 广播接收配置，支持无 UI 批量部署

支持的配置操作：

1. 设置服务器地址：
   adb shell am broadcast -a com.tunnel.adb.CONFIG \
     --es server_host "your.server.com" \
     --ei server_port 9000 \
     -n com.tunnel.adb/.config.ConfigReceiver

2. 设置设备 ID：
   adb shell am broadcast -a com.tunnel.adb.CONFIG \
     --es device_id "phone_042" \
     -n com.tunnel.adb/.config.ConfigReceiver

3. 启动隧道服务：
   adb shell am broadcast -a com.tunnel.adb.START \
     -n com.tunnel.adb/.config.ConfigReceiver

4. 停止隧道服务：
   adb shell am broadcast -a com.tunnel.adb.STOP \
     -n com.tunnel.adb/.config.ConfigReceiver

5. 查询状态（通过 logcat 输出）：
   adb shell am broadcast -a com.tunnel.adb.STATUS \
     -n com.tunnel.adb/.config.ConfigReceiver

配置存储：SharedPreferences，key 前缀 "tunnel_"
```

### AndroidManifest.xml 权限

```xml
<uses-permission android:name="android.permission.INTERNET" />
<uses-permission android:name="android.permission.FOREGROUND_SERVICE" />
<uses-permission android:name="android.permission.FOREGROUND_SERVICE_DATA_SYNC" />
<uses-permission android:name="android.permission.RECEIVE_BOOT_COMPLETED" />
<uses-permission android:name="android.permission.ACCESS_NETWORK_STATE" />
<uses-permission android:name="android.permission.WAKE_LOCK" />
<uses-permission android:name="android.permission.REQUEST_IGNORE_BATTERY_OPTIMIZATIONS" />
```

注意：**不声明任何 VPN 相关权限，不声明 BIND_VPN_SERVICE**

---

## 模块二：服务器端

### 技术栈

- 语言：Kotlin (JVM) 或 Go（二选一，推荐 Go 便于部署）
- 如选 Go：使用 gorilla/websocket 或 nhooyr.io/websocket
- 如选 Kotlin：使用 Ktor + WebSocket
- 本文档以 **Go** 为例描述

### 项目结构

```
server/
├── main.go                    # 入口，启动各模块
├── config/
│   └── config.go             # 配置加载（YAML）
├── ws/
│   ├── server.go             # WebSocket 服务器
│   ├── handler.go            # 连接处理、消息分发
│   └── protocol.go           # 协议解析（与 Android 端一致）
├── proxy/
│   ├── manager.go            # 设备连接池管理
│   ├── adb_proxy.go          # ADB TCP 代理监听
│   └── channel.go            # 通道桥接逻辑
├── api/
│   └── http_api.go           # 管理 API
└── config.yaml               # 配置文件
```

### config.yaml

```yaml
server:
  ws_listen: "0.0.0.0:9000"        # WebSocket 监听地址
  api_listen: "0.0.0.0:8080"       # 管理 API 监听地址
  tls_cert: "/etc/tunnel/cert.pem" # TLS 证书（生产环境必须启用）
  tls_key: "/etc/tunnel/key.pem"   # TLS 私钥

proxy:
  port_range_start: 10000          # ADB 代理端口范围起始
  port_range_end: 10999            # ADB 代理端口范围结束
  port_assignment: "dynamic"       # dynamic：按连接顺序分配 / static：按 device_id 哈希固定分配

tunnel:
  heartbeat_interval: 15           # 心跳间隔（秒）
  heartbeat_timeout: 45            # 心跳超时（秒）
  max_channels_per_device: 10      # 单设备最大通道数
  read_buffer_size: 65536          # 读缓冲区
  write_buffer_size: 65536         # 写缓冲区
```

### WebSocket Server (ws/server.go) 要求

```
核心职责：接受手机 WebSocket 连接，管理设备会话

连接处理流程：
1. 接受 WebSocket 连接，升级协议
2. 等待 REGISTER 消息（5秒超时，超时断开）
3. 验证 device_id 是否合法
4. 检查是否已有同 device_id 的连接（有则踢掉旧连接）
5. 为设备分配 ADB 代理端口
6. 回复 REGISTER_ACK（含分配的端口号）
7. 启动心跳监控
8. 进入消息循环

消息循环：
- 读取 Binary 消息
- 解析 msg_type 和 channel_id
- HEARTBEAT → 回复 HEARTBEAT_ACK
- CHANNEL_READY → 通知对应 adb_proxy 通道已就绪
- CHANNEL_DATA → 将 payload 转发给对应 ADB TCP 连接
- CHANNEL_CLOSE → 关闭对应 ADB TCP 连接
- CHANNEL_ERROR → 通知调用方通道建立失败

连接断开时：
- 释放该设备的 ADB 代理端口
- 关闭所有该设备的活跃通道
- 从连接池移除
- 记录日志
```

### ADB Proxy (proxy/adb_proxy.go) 要求

```
核心职责：为每台在线手机监听一个本地 TCP 端口，接受 ADB 连接

设备上线时：
1. 分配一个空闲端口（如 10042）
2. 在该端口启动 TCP Listener
3. 记录映射关系：10042 → device_id: "phone_042"

收到 TCP 连接时（即有人执行 adb connect 127.0.0.1:10042）：
1. 生成唯一 channel_id
2. 通过 WebSocket 向对应手机发送 OPEN_CHANNEL（携带 channel_id）
3. 等待 CHANNEL_READY（3秒超时）
4. 收到 READY → 开始双向桥接数据
5. 收到 ERROR 或超时 → 关闭 TCP 连接，返回错误

数据桥接：
- ADB TCP → 读数据 → 封装 CHANNEL_DATA → 发到 WebSocket
- WebSocket CHANNEL_DATA → 提取 payload → 写到 ADB TCP
- 任一方关闭 → 发送 CHANNEL_CLOSE → 关闭另一方

设备离线时：
- 关闭该端口的 TCP Listener
- 关闭所有活跃通道
- 释放端口回端口池
```

### 管理 API (api/http_api.go) 要求

```
核心职责：提供设备管理和状态查询的 HTTP API

接口列表：

GET /api/devices
  返回所有在线设备列表：
  [
    {
      "device_id": "phone_042",
      "model": "Pixel 6",
      "android_version": "13",
      "proxy_port": 10042,
      "connected_at": "2025-01-01T00:00:00Z",
      "last_heartbeat": "2025-01-01T00:01:00Z",
      "active_channels": 2,
      "remote_addr": "1.2.3.4:54321"
    }
  ]

GET /api/devices/:device_id
  返回单个设备详情

DELETE /api/devices/:device_id
  强制断开指定设备连接

GET /api/stats
  返回系统统计：
  {
    "total_devices": 150,
    "total_active_channels": 45,
    "port_range": "10000-10999",
    "ports_used": 150,
    "uptime_seconds": 86400
  }

POST /api/devices/:device_id/adb
  body: {"command": "shell ls /sdcard"}
  便捷 API：直接通过 HTTP 向指定手机发送 ADB 命令并返回结果
  内部流程：创建临时通道 → 执行 adb 命令 → 返回输出 → 关闭通道
```

---

## 部署和使用流程

### 一、服务器部署

```bash
# 1. 编译服务器
cd server && go build -o tunnel-server .

# 2. 生成 TLS 证书（生产环境用正式证书）
openssl req -x509 -newkey rsa:4096 -keyout key.pem -out cert.pem -days 365 -nodes

# 3. 编辑配置文件
vim config.yaml

# 4. 启动
./tunnel-server -config config.yaml

# 5. 验证
curl http://localhost:8080/api/stats
```

### 二、Android App 批量部署脚本

```bash
#!/bin/bash
# deploy.sh - 批量部署隧道 App 到所有手机
# 使用方式：./deploy.sh <server_host> <server_port>

SERVER_HOST=$1
SERVER_PORT=$2
APK_PATH="./tunnel-app.apk"

# 获取所有已连接的设备（首次通过 USB 或局域网 ADB）
DEVICES=$(adb devices | grep -v "List" | grep "device$" | awk '{print $1}')

INDEX=1
for DEVICE in $DEVICES; do
    DEVICE_ID="phone_$(printf '%03d' $INDEX)"
    echo "=== Deploying to $DEVICE as $DEVICE_ID ==="

    # 安装 APK
    adb -s $DEVICE install -r $APK_PATH

    # 关闭电池优化
    adb -s $DEVICE shell dumpsys deviceidle whitelist +com.tunnel.adb

    # 配置服务器地址和设备 ID
    adb -s $DEVICE shell am broadcast -a com.tunnel.adb.CONFIG \
        --es server_host "$SERVER_HOST" \
        --ei server_port $SERVER_PORT \
        --es device_id "$DEVICE_ID" \
        -n com.tunnel.adb/.config.ConfigReceiver

    # 开启 ADB TCP 模式
    adb -s $DEVICE tcpip 5555

    # 启动隧道服务
    adb -s $DEVICE shell am broadcast -a com.tunnel.adb.START \
        -n com.tunnel.adb/.config.ConfigReceiver

    echo "=== $DEVICE_ID deployed ==="
    INDEX=$((INDEX + 1))
done

echo "Deployment complete. $((INDEX - 1)) devices configured."
```

### 三、日常使用

```bash
# 查看所有在线手机
curl http://server:8080/api/devices

# 通过映射端口连接指定手机的 ADB
adb connect 127.0.0.1:10042

# 正常使用 ADB 命令
adb -s 127.0.0.1:10042 shell screencap -p /sdcard/screen.png
adb -s 127.0.0.1:10042 pull /sdcard/screen.png ./screen_042.png

# 断开
adb disconnect 127.0.0.1:10042
```

---

## 性能优化要点

### 大流量传输（图片回传场景）

1. **WebSocket 二进制帧**：必须使用 Binary 帧，不使用 Text 帧，避免 Base64 编码开销
2. **读写缓冲区**：本地 Socket 和 WebSocket 都使用 64KB 缓冲区
3. **TCP_NODELAY**：本地 ADB 连接设置 `tcpNoDelay = true`，禁用 Nagle 算法
4. **并发通道**：支持同一台手机同时开多条通道，可以一边截图一边执行命令
5. **背压控制**：当 WebSocket 发送队列堆积超过 1MB 时，暂停从本地 Socket 读取，避免内存爆炸

### Android 端省电和稳定性

1. 心跳间隔 15 秒是在保活和省电之间的平衡，不要低于 10 秒
2. 使用 `WakeLock` 保证网络操作不被系统休眠打断，但使用 PARTIAL_WAKE_LOCK 而非 FULL
3. WebSocket 空闲时只有心跳流量，每分钟约 4 个包，功耗极低
4. 网络切换时（WiFi 断开重连、移动网络切换）通过 `ConnectivityManager.NetworkCallback` 感知，主动触发重连

### 服务器端并发

1. Go goroutine 天然适合高并发：每个 WebSocket 连接一个 goroutine，每个通道一对 goroutine
2. 200 台手机 × 平均 2 通道 = 400 goroutine × 2（读写）= 800 goroutine，Go 轻松处理
3. 端口分配使用 sync.Map 保证线程安全
4. WebSocket 写操作需要加互斥锁（gorilla/websocket 的 WriteMessage 不是并发安全的）

---

## 安全考量

1. **TLS 加密**：生产环境必须使用 wss://，防止中间人篡改 ADB 数据流
2. **设备认证**：REGISTER 消息中包含预共享 token（通过 ADB broadcast 配置），服务器验证 token 有效性
3. **端口绑定**：ADB Proxy 端口只监听 127.0.0.1，不对外暴露。如需远程访问，通过 SSH 隧道或其他安全通道
4. **日志脱敏**：日志中不记录 ADB 数据内容，只记录连接/断开/通道创建事件

---

## 测试验收标准

1. **基础连通**：App 安装后通过 ADB broadcast 配置，能成功连接服务器，服务器 API 显示设备在线
2. **ADB 操作**：通过映射端口执行 `adb shell ls`、`adb push`、`adb pull` 均正常
3. **大文件传输**：`adb pull` 一个 50MB 文件，传输完整且速度不低于可用带宽的 70%
4. **截图回传**：连续执行 100 次 `screencap + pull`，成功率 > 99%
5. **断线重连**：手机 WiFi 断开 30 秒后重连，App 在 10 秒内恢复 WebSocket 连接
6. **多设备**：同时连接 50 台手机，各自独立操作互不干扰
7. **长时间稳定性**：连续运行 72 小时，无内存泄漏、无连接丢失
8. **VPN 检测**：安装 App 后运行业务 App，`NetworkCapabilities` 检测不到 VPN，系统状态栏无 VPN 图标

---

## FAQ（开发时注意）

**Q：为什么不用 HTTP/2 或 gRPC 替代 WebSocket？**
A：WebSocket 支持全双工、低开销的二进制帧，最适合这种双向流式数据转发场景。HTTP/2 需要处理流控和 HPACK 复杂性，gRPC 的 protobuf 序列化对原始二进制转发是多余的。

**Q：为什么 channel_id 用 4 字节而非 2 字节？**
A：虽然单设备通道上限是 10，但 channel_id 是全局唯一的（由服务器递增分配），4 字节确保在高频创建销毁通道时不会复用冲突。

**Q：手机上的 ADB TCP 模式（5555端口）重启后会关闭怎么办？**
A：这个需要外部机制保证。方案是：App 定期检测 5555 端口是否可连接，如果不可连接则通过管理 API 上报状态，运维侧通过其他手段（如 Tasker 或定时任务）重新执行 `setprop service.adb.tcp.port 5555 && stop adbd && start adbd`（此操作需要手机有一定权限，视具体手机型号处理）。

**Q：OkHttp WebSocket 的消息大小限制？**
A：OkHttp 默认无消息大小限制，但建议单个 CHANNEL_DATA 的 payload 不超过 64KB。大于 64KB 的数据在上层拆分为多个帧发送。
