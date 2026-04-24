package com.tunnel.adb

import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.PowerManager
import android.provider.Settings
import android.widget.Button
import android.widget.TextView
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
import com.tunnel.adb.config.TunnelConfig
import com.tunnel.adb.service.TunnelService

class MainActivity : AppCompatActivity() {

    private lateinit var tvDeviceId: TextView
    private lateinit var tvStatus: TextView
    private lateinit var tvServer: TextView
    private lateinit var btnStart: Button
    private lateinit var btnStop: Button
    private lateinit var btnBattery: Button

    private val config by lazy { TunnelConfig(this) }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_main)

        tvDeviceId = findViewById(R.id.tvDeviceId)
        tvStatus = findViewById(R.id.tvStatus)
        tvServer = findViewById(R.id.tvServer)
        btnStart = findViewById(R.id.btnStart)
        btnStop = findViewById(R.id.btnStop)
        btnBattery = findViewById(R.id.btnBattery)

        refreshUI()

        btnStart.setOnClickListener {
            startService()
        }

        btnStop.setOnClickListener {
            stopService()
        }

        btnBattery.setOnClickListener {
            requestBatteryOptimization()
        }
    }

    override fun onResume() {
        super.onResume()
        refreshUI()
    }

    private fun refreshUI() {
        tvDeviceId.text = "Device ID: ${config.deviceId.ifEmpty { "--" }}"
        tvServer.text = "Server: ${config.serverHost}:${config.serverPort}"
        tvStatus.text = "Status: ${if (TunnelService.isRunning) "Connected" else "Disconnected"}"
    }

    private fun startService() {
        val intent = Intent(this, TunnelService::class.java)
        ContextCompat.startForegroundService(this, intent)
        tvStatus.text = "Status: Starting..."
    }

    private fun stopService() {
        val intent = Intent(this, TunnelService::class.java)
        stopService(intent)
        tvStatus.text = "Status: Stopped"
    }

    private fun requestBatteryOptimization() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
            val intent = Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS).apply {
                data = Uri.parse("package:$packageName")
            }
            startActivity(intent)
        }
    }
}
