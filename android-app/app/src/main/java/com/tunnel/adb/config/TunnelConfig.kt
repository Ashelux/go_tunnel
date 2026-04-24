package com.tunnel.adb.config

import android.content.Context
import android.content.SharedPreferences

class TunnelConfig(context: Context) {

    private val prefs: SharedPreferences =
        context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)

    var serverHost: String
        get() = prefs.getString(KEY_SERVER_HOST, "") ?: ""
        set(value) = prefs.edit().putString(KEY_SERVER_HOST, value).apply()

    var serverPort: Int
        get() = prefs.getInt(KEY_SERVER_PORT, 9000)
        set(value) = prefs.edit().putInt(KEY_SERVER_PORT, value).apply()

    var deviceId: String
        get() = prefs.getString(KEY_DEVICE_ID, "") ?: ""
        set(value) = prefs.edit().putString(KEY_DEVICE_ID, value).apply()

    var token: String
        get() = prefs.getString(KEY_TOKEN, "") ?: ""
        set(value) = prefs.edit().putString(KEY_TOKEN, value).apply()

    var useTls: Boolean
        get() = prefs.getBoolean(KEY_USE_TLS, false)
        set(value) = prefs.edit().putBoolean(KEY_USE_TLS, value).apply()

    companion object {
        private const val PREFS_NAME = "tunnel_config"
        private const val KEY_SERVER_HOST = "tunnel_server_host"
        private const val KEY_SERVER_PORT = "tunnel_server_port"
        private const val KEY_DEVICE_ID = "tunnel_device_id"
        private const val KEY_TOKEN = "tunnel_token"
        private const val KEY_USE_TLS = "tunnel_use_tls"
    }
}
