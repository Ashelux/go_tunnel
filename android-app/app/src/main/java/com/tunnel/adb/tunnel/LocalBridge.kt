package com.tunnel.adb.tunnel

import com.tunnel.adb.util.Logger
import kotlinx.coroutines.*
import java.net.Socket
import java.util.concurrent.atomic.AtomicBoolean

class LocalBridge(
    private val channelId: Int,
    private val webSocketManager: WebSocketManager,
    private val onClose: () -> Unit
) {

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var socket: Socket? = null
    private val closed = AtomicBoolean(false)

    fun connect(): Boolean {
        return try {
            socket = Socket("127.0.0.1", 5555).apply {
                tcpNoDelay = true
                sendBufferSize = 256 * 1024
                receiveBufferSize = 256 * 1024
                soTimeout = 60000
            }
            startReadLoop()
            true
        } catch (e: Exception) {
            Logger.e("LocalBridge", "failed to connect to 127.0.0.1:5555", e)
            false
        }
    }

    fun write(data: ByteArray) {
        try {
            socket?.getOutputStream()?.write(data)
        } catch (e: Exception) {
            Logger.e("LocalBridge", "write error on channel $channelId", e)
            close()
        }
    }

    fun close() {
        if (closed.getAndSet(true)) return
        scope.cancel()
        try {
            socket?.close()
        } catch (_: Exception) {
        }
        socket = null
        onClose()
    }

    private fun startReadLoop() {
        scope.launch {
            val buffer = ByteArray(65536)
            val input = socket?.getInputStream() ?: return@launch
            try {
                while (isActive) {
                    val n = input.read(buffer)
                    if (n < 0) {
                        break
                    }
                    if (n > 0) {
                        val payload = buffer.copyOf(n)
                        val msg = Protocol.encodeMessage(Protocol.MSG_CHANNEL_DATA, channelId, payload)
                        webSocketManager.send(msg)
                    }
                }
            } catch (e: Exception) {
                if (!closed.get()) {
                    Logger.e("LocalBridge", "read error on channel $channelId", e)
                }
            } finally {
                if (!closed.get()) {
                    val msg = Protocol.encodeMessage(Protocol.MSG_CHANNEL_CLOSE, channelId, ByteArray(0))
                    webSocketManager.send(msg)
                    close()
                }
            }
        }
    }
}
