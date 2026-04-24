package com.tunnel.adb.tunnel

import java.nio.ByteBuffer
import org.json.JSONObject

object Protocol {

    const val MSG_REGISTER: Byte = 0x01
    const val MSG_REGISTER_ACK: Byte = 0x02
    const val MSG_HEARTBEAT: Byte = 0x03
    const val MSG_HEARTBEAT_ACK: Byte = 0x04
    const val MSG_OPEN_CHANNEL: Byte = 0x10
    const val MSG_CHANNEL_READY: Byte = 0x11
    const val MSG_CHANNEL_DATA: Byte = 0x12
    const val MSG_CHANNEL_CLOSE: Byte = 0x13
    const val MSG_CHANNEL_ERROR: Byte = 0x14

    @JvmStatic
    fun encodeMessage(msgType: Byte, channelId: Int, payload: ByteArray): ByteArray {
        val buffer = ByteBuffer.allocate(9 + payload.size)
        buffer.put(msgType)
        buffer.putInt(channelId)
        buffer.putInt(payload.size)
        buffer.put(payload)
        return buffer.array()
    }

    @JvmStatic
    fun decodeMessage(data: ByteArray): Message? {
        if (data.size < 9) return null
        val buffer = ByteBuffer.wrap(data)
        val msgType = buffer.get()
        val channelId = buffer.int
        val payloadLen = buffer.int
        if (data.size < 9 + payloadLen) return null
        val payload = ByteArray(payloadLen)
        buffer.get(payload)
        return Message(msgType, channelId, payload)
    }

    @JvmStatic
    fun buildRegisterPayload(deviceId: String, model: String, androidVersion: String, appVersion: String): ByteArray {
        val json = JSONObject().apply {
            put("device_id", deviceId)
            put("model", model)
            put("android_version", androidVersion)
            put("app_version", appVersion)
        }
        return json.toString().toByteArray(Charsets.UTF_8)
    }

    data class Message(
        val msgType: Byte,
        val channelId: Int,
        val payload: ByteArray
    ) {
        override fun equals(other: Any?): Boolean {
            if (this === other) return true
            if (javaClass != other?.javaClass) return false
            other as Message
            if (msgType != other.msgType) return false
            if (channelId != other.channelId) return false
            if (!payload.contentEquals(other.payload)) return false
            return true
        }

        override fun hashCode(): Int {
            var result = msgType.toInt()
            result = 31 * result + channelId
            result = 31 * result + payload.contentHashCode()
            return result
        }
    }
}
