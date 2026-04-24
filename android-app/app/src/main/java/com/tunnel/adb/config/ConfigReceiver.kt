package com.tunnel.adb.config

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.util.Log
import com.tunnel.adb.service.TunnelService
import com.tunnel.adb.util.Logger

class ConfigReceiver : BroadcastReceiver() {

    override fun onReceive(context: Context, intent: Intent) {
        val action = intent.action ?: return
        val config = TunnelConfig(context)

        when (action) {
            "com.tunnel.adb.CONFIG" -> {
                intent.getStringExtra("server_host")?.let {
                    config.serverHost = it
                    Logger.i("Config", "server_host set to $it")
                }
                intent.getIntExtra("server_port", -1).takeIf { it > 0 }?.let {
                    config.serverPort = it
                    Logger.i("Config", "server_port set to $it")
                }
                intent.getStringExtra("device_id")?.let {
                    config.deviceId = it
                    Logger.i("Config", "device_id set to $it")
                }
                intent.getStringExtra("token")?.let {
                    config.token = it
                    Logger.i("Config", "token updated")
                }
                intent.getBooleanExtra("use_tls", false).let {
                    config.useTls = it
                    Logger.i("Config", "use_tls set to $it")
                }
            }
            "com.tunnel.adb.START" -> {
                Logger.i("Config", "starting tunnel service")
                val serviceIntent = Intent(context, TunnelService::class.java)
                context.startForegroundService(serviceIntent)
            }
            "com.tunnel.adb.STOP" -> {
                Logger.i("Config", "stopping tunnel service")
                val serviceIntent = Intent(context, TunnelService::class.java)
                context.stopService(serviceIntent)
            }
            "com.tunnel.adb.STATUS" -> {
                val status = if (TunnelService.isRunning) "running" else "stopped"
                Logger.i("Config", "tunnel service status: $status")
                Log.i("TunnelStatus", "device_id=${config.deviceId}, server=${config.serverHost}:${config.serverPort}, status=$status")
            }
        }
    }
}
