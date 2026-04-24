package com.tunnel.adb.tunnel

import com.tunnel.adb.util.Logger
import java.util.concurrent.ConcurrentHashMap

class ChannelMultiplexer(private val webSocketManager: WebSocketManager) {

    private val bridges = ConcurrentHashMap<Int, LocalBridge>()
    private val maxChannels = 10

    fun onMessage(data: ByteArray) {
        val msg = Protocol.decodeMessage(data) ?: return
        when (msg.msgType) {
            Protocol.MSG_OPEN_CHANNEL -> handleOpenChannel(msg.channelId)
            Protocol.MSG_CHANNEL_DATA -> handleChannelData(msg.channelId, msg.payload)
            Protocol.MSG_CHANNEL_CLOSE -> handleChannelClose(msg.channelId)
            Protocol.MSG_HEARTBEAT -> handleHeartbeat()
            Protocol.MSG_HEARTBEAT_ACK -> { /* handled by WebSocketManager */ }
            Protocol.MSG_REGISTER_ACK -> Logger.i("Multiplexer", "register ack received")
            else -> Logger.w("Multiplexer", "unknown message type: ${msg.msgType}")
        }
    }

    fun onDisconnected() {
        val ids = bridges.keys.toList()
        for (id in ids) {
            bridges.remove(id)?.close()
        }
    }

    private fun handleOpenChannel(channelId: Int) {
        if (bridges.size >= maxChannels) {
            Logger.w("Multiplexer", "max channels reached, rejecting $channelId")
            val msg = Protocol.encodeMessage(Protocol.MSG_CHANNEL_ERROR, channelId, "max channels reached".toByteArray())
            webSocketManager.send(msg)
            return
        }

        val bridge = LocalBridge(channelId, webSocketManager) {
            bridges.remove(channelId)
        }

        if (bridge.connect()) {
            bridges[channelId] = bridge
            val msg = Protocol.encodeMessage(Protocol.MSG_CHANNEL_READY, channelId, ByteArray(0))
            webSocketManager.send(msg)
            Logger.i("Multiplexer", "channel $channelId opened")
        } else {
            val msg = Protocol.encodeMessage(Protocol.MSG_CHANNEL_ERROR, channelId, "adb connect failed".toByteArray())
            webSocketManager.send(msg)
        }
    }

    private fun handleChannelData(channelId: Int, data: ByteArray) {
        val bridge = bridges[channelId]
        if (bridge != null) {
            bridge.write(data)
        } else {
            Logger.w("Multiplexer", "no bridge for channel $channelId, sending close")
            val msg = Protocol.encodeMessage(Protocol.MSG_CHANNEL_CLOSE, channelId, ByteArray(0))
            webSocketManager.send(msg)
        }
    }

    private fun handleChannelClose(channelId: Int) {
        bridges.remove(channelId)?.close()
        Logger.i("Multiplexer", "channel $channelId closed")
    }

    private fun handleHeartbeat() {
        val msg = Protocol.encodeMessage(Protocol.MSG_HEARTBEAT_ACK, 0, ByteArray(0))
        webSocketManager.send(msg)
    }
}
