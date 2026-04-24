#!/bin/bash
# deploy.sh - 批量部署隧道 App 到所有手机
# 使用方式：./deploy.sh <server_host> <server_port>

SERVER_HOST=$1
SERVER_PORT=$2
APK_PATH="./tunnel-app.apk"

if [ -z "$SERVER_HOST" ] || [ -z "$SERVER_PORT" ]; then
    echo "Usage: $0 <server_host> <server_port>"
    exit 1
fi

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
