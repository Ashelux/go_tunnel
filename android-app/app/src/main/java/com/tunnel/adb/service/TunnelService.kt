package com.tunnel.adb.service

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.os.Build
import android.os.IBinder
import android.os.PowerManager
import androidx.core.app.NotificationCompat
import com.tunnel.adb.MainActivity
import com.tunnel.adb.R
import com.tunnel.adb.config.TunnelConfig
import com.tunnel.adb.tunnel.ChannelMultiplexer
import com.tunnel.adb.tunnel.WebSocketManager
import com.tunnel.adb.util.Logger

class TunnelService : Service() {

    private lateinit var webSocketManager: WebSocketManager
    private lateinit var multiplexer: ChannelMultiplexer
    private var wakeLock: PowerManager.WakeLock? = null
    private var connectivityCallback: ConnectivityManager.NetworkCallback? = null

    override fun onCreate() {
        super.onCreate()
        instance = this
        isRunning = true

        webSocketManager = WebSocketManager(this)
        multiplexer = ChannelMultiplexer(webSocketManager)
        webSocketManager.multiplexer = multiplexer

        // Acquire partial wake lock
        val powerManager = getSystemService(Context.POWER_SERVICE) as PowerManager
        wakeLock = powerManager.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "ADBTunnel::WakeLock").apply {
            setReferenceCounted(false)
        }
        wakeLock?.acquire(10 * 60 * 1000L)

        registerNetworkCallback()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        startForeground()
        webSocketManager.start()
        return START_STICKY
    }

    override fun onDestroy() {
        isRunning = false
        instance = null
        webSocketManager.stop()
        wakeLock?.release()
        unregisterNetworkCallback()
        super.onDestroy()
    }

    override fun onBind(intent: Intent?): IBinder? = null

    private fun startForeground() {
        val channelId = "tunnel_channel"
        val channelName = getString(R.string.channel_name)
        val notificationManager = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val channel = NotificationChannel(
                channelId,
                channelName,
                NotificationManager.IMPORTANCE_LOW
            )
            notificationManager.createNotificationChannel(channel)
        }

        val config = TunnelConfig(this)
        val pendingIntent = PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_IMMUTABLE
        )

        val notification = NotificationCompat.Builder(this, channelId)
            .setContentTitle("ADB Tunnel")
            .setContentText("${config.deviceId} - Connected")
            .setSmallIcon(android.R.drawable.ic_menu_compass)
            .setContentIntent(pendingIntent)
            .setOngoing(true)
            .build()

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            startForeground(
                1,
                notification,
                ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC
            )
        } else {
            startForeground(1, notification)
        }
    }

    private fun registerNetworkCallback() {
        val connectivityManager = getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
        val request = NetworkRequest.Builder()
            .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
            .build()

        connectivityCallback = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                Logger.i("TunnelService", "network available, triggering reconnect")
                webSocketManager.stop()
                webSocketManager.start()
            }

            override fun onLost(network: Network) {
                Logger.i("TunnelService", "network lost")
            }
        }

        connectivityManager.registerNetworkCallback(request, connectivityCallback!!)
    }

    private fun unregisterNetworkCallback() {
        connectivityCallback?.let {
            val connectivityManager = getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
            connectivityManager.unregisterNetworkCallback(it)
        }
    }

    companion object {
        @Volatile
        var isRunning = false

        private var instance: TunnelService? = null
    }
}
