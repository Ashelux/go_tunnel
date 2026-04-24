package com.tunnel.adb.util

import android.content.Context
import android.os.Build

object DeviceInfo {

    fun getDeviceId(context: Context): String {
        return Build.SERIAL ?: Build.ID ?: "unknown"
    }

    fun getModel(): String {
        return Build.MODEL ?: "unknown"
    }

    fun getAndroidVersion(): String {
        return Build.VERSION.RELEASE ?: "unknown"
    }
}
