package com.tunnel.adb.tunnel

import android.content.Context
import com.tunnel.adb.config.TunnelConfig
import com.tunnel.adb.util.DeviceInfo
import com.tunnel.adb.util.Logger
import kotlinx.coroutines.*
import kotlinx.coroutines.channels.Channel
import okhttp3.*
import okhttp3.WebSocket
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger

class WebSocketManager(
    private val context: Context
) {
    lateinit var multiplexer: ChannelMultiplexer

    private val config = TunnelConfig(context)
    private val client: OkHttpClient = OkHttpClient.Builder()
        .pingInterval(30, TimeUnit.SECONDS)
        .readTimeout(0, TimeUnit.SECONDS)
        .writeTimeout(0, TimeUnit.SECONDS)
        .build()

    private var webSocket: WebSocket? = null
    private val sendChannel = Channel<ByteArray>(Channel.BUFFERED)
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val isRunning = AtomicBoolean(false)
    private val reconnectAttempt = AtomicInteger(0)
    private var heartbeatJob: Job? = null
    private var lastReceivedTime = System.currentTimeMillis()
    private var sendJob: Job? = null

    @Volatile
    var connected = false
        private set

    fun start() {
        if (isRunning.getAndSet(true)) return
        connect()
        startSendLoop()
    }

    fun stop() {
        isRunning.set(false)
        heartbeatJob?.cancel()
        sendJob?.cancel()
        webSocket?.close(1000, "client stopping")
        webSocket = null
        connected = false
    }

    fun send(data: ByteArray) {
        if (!connected) return
        scope.launch {
            sendChannel.send(data)
        }
    }

    private fun connect() {
        val host = config.serverHost
        val port = config.serverPort
        if (host.isEmpty()) {
            Logger.w("WebSocket", "server host not configured")
            scheduleReconnect()
            return
        }

        val protocol = if (config.useTls) "wss" else "ws"
        val url = "$protocol://$host:$port/tunnel"
        val request = Request.Builder()
            .url(url)
            .header("X-Device-Id", config.deviceId)
            .build()

        webSocket = client.newWebSocket(request, object : WebSocketListener() {
            override fun onOpen(socket: WebSocket, response: Response) {
                Logger.i("WebSocket", "connected to $url")
                connected = true
                reconnectAttempt.set(0)
                lastReceivedTime = System.currentTimeMillis()
                sendRegister()
                startHeartbeat()
            }

            override fun onMessage(socket: WebSocket, bytes: okio.ByteString) {
                lastReceivedTime = System.currentTimeMillis()
                multiplexer.onMessage(bytes.toByteArray())
            }

            override fun onClosing(socket: WebSocket, code: Int, reason: String) {
                Logger.i("WebSocket", "closing: $code $reason")
                socket.close(code, reason)
            }

            override fun onClosed(socket: WebSocket, code: Int, reason: String) {
                Logger.i("WebSocket", "closed: $code $reason")
                onDisconnected()
            }

            override fun onFailure(socket: WebSocket, t: Throwable, response: Response?) {
                Logger.e("WebSocket", "failure: ${t.message}", t)
                onDisconnected()
            }
        })
    }

    private fun onDisconnected() {
        connected = false
        heartbeatJob?.cancel()
        multiplexer.onDisconnected()
        if (isRunning.get()) {
            scheduleReconnect()
        }
    }

    private fun scheduleReconnect() {
        val attempt = reconnectAttempt.incrementAndGet()
        val baseDelay = when {
            attempt <= 1 -> 1000L
            attempt <= 2 -> 2000L
            attempt <= 3 -> 4000L
            attempt <= 4 -> 8000L
            attempt <= 5 -> 16000L
            else -> 30000L
        }
        val jitter = (baseDelay * 0.2 * Math.random()).toLong()
        val delay = baseDelay + if (Math.random() > 0.5) jitter else -jitter

        Logger.i("WebSocket", "reconnecting in ${delay}ms (attempt $attempt)")
        scope.launch {
            delay(delay)
            if (isRunning.get()) {
                connect()
            }
        }
    }

    private fun sendRegister() {
        val payload = Protocol.buildRegisterPayload(
            config.deviceId,
            DeviceInfo.getModel(),
            DeviceInfo.getAndroidVersion(),
            "1.0"
        )
        val msg = Protocol.encodeMessage(Protocol.MSG_REGISTER, 0, payload)
        send(msg)
    }

    private fun startHeartbeat() {
        heartbeatJob?.cancel()
        heartbeatJob = scope.launch {
            while (isActive && connected) {
                delay(15000)
                if (!connected) break
                val msg = Protocol.encodeMessage(Protocol.MSG_HEARTBEAT, 0, ByteArray(0))
                send(msg)
                if (System.currentTimeMillis() - lastReceivedTime > 45000) {
                    Logger.w("WebSocket", "heartbeat timeout")
                    webSocket?.close(1001, "heartbeat timeout")
                    break
                }
            }
        }
    }

    private fun startSendLoop() {
        sendJob = scope.launch {
            for (data in sendChannel) {
                try {
                    webSocket?.send(okio.ByteString.of(*data))
                } catch (e: Exception) {
                    Logger.e("WebSocket", "send error", e)
                }
            }
        }
    }
}
