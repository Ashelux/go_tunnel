package com.tunnel.adb.service

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import com.tunnel.adb.util.Logger

class BootReceiver : BroadcastReceiver() {

    override fun onReceive(context: Context, intent: Intent) {
        when (intent.action) {
            Intent.ACTION_BOOT_COMPLETED,
            Intent.ACTION_USER_PRESENT -> {
                Logger.i("BootReceiver", "received ${intent.action}, starting tunnel service")
                val serviceIntent = Intent(context, TunnelService::class.java)
                context.startForegroundService(serviceIntent)
            }
        }
    }
}
