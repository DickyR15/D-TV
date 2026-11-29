package com.dickyr15.dtv

import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.os.Bundle
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.Message
import android.os.Messenger
import io.flutter.plugin.common.MethodChannel

/** Binder request/response; one request at a time, no app secrets. */
class DtvJsWorkerClient(private val context: Context) {
    private val handler = Handler(Looper.getMainLooper())
    private var active: ServiceConnection? = null
    private var pending: MethodChannel.Result? = null
    private var timeout: Runnable? = null
    fun evaluate(request: String, result: MethodChannel.Result, channel: MethodChannel) {
        val bytes = request.toByteArray(Charsets.UTF_8)
        // Keep well below the shared Binder transaction buffer.
        if (bytes.isEmpty() || bytes.size > 700 * 1024) {
            result.error("JS_SIZE", "JS 工作輸入過大", null); return
        }
        if (pending != null) { result.error("JS_BUSY", "JS 工作程序忙碌", null); return }
        pending = result
        val reply = Messenger(Handler(Looper.getMainLooper()) { message ->
            if (pending !== result) return@Handler true
            if (message.what == 3) {
                val bytes = message.data.getByteArray("httpRequest")
                val target = message.replyTo
                if (bytes == null || bytes.isEmpty() || bytes.size > 16 * 1024 || target == null) {
                    finish(null)
                } else {
                    fun respond(value: String?) {
                        if (pending !== result) return
                        val answer = Message.obtain(null, 4)
                        answer.data = Bundle().apply {
                            val data = value?.toByteArray(Charsets.UTF_8)
                            if (data != null && data.size <= 512 * 1024) putByteArray("httpResult", data)
                        }
                        runCatching { target.send(answer) }
                    }
                    channel.invokeMethod("httpFetch", bytes.toString(Charsets.UTF_8), object : MethodChannel.Result {
                        override fun success(value: Any?) = respond(value as? String)
                        override fun error(code: String, message: String?, details: Any?) = respond(null)
                        override fun notImplemented() = respond(null)
                    })
                }
            } else if (message.what == 2) {
                val value = message.data.getByteArray("result")
                if (value != null && value.isNotEmpty() && value.size <= 256 * 1024) {
                    finish(value.toString(Charsets.UTF_8))
                } else finish(null)
            }
            true
        })
        val connection = object : ServiceConnection {
            override fun onServiceConnected(name: ComponentName, service: IBinder) {
                if (active !== this) return
                val msg = Message.obtain(null, 1)
                msg.replyTo = reply
                msg.data = Bundle().apply { putByteArray("request", bytes) }
                if (runCatching { Messenger(service).send(msg) }.isFailure) finish(null)
            }
            override fun onServiceDisconnected(name: ComponentName) { if (active === this) finish(null) }
            override fun onBindingDied(name: ComponentName) { if (active === this) finish(null) }
            override fun onNullBinding(name: ComponentName) { if (active === this) finish(null) }
        }
        active = connection
        val bound = runCatching { context.bindService(Intent(context, DtvJsWorkerService::class.java),
            connection, Context.BIND_AUTO_CREATE) }.getOrDefault(false)
        if (!bound) { finish(null); return }
        timeout = Runnable { finish(null) }.also { handler.postDelayed(it, 11000) }
    }
    private fun finish(value: String?) {
        val result = pending ?: return
        pending = null
        timeout?.let { handler.removeCallbacks(it) }; timeout = null
        val connection = active; active = null
        if (connection != null) runCatching { context.unbindService(connection) }
        if (value != null) result.success(value)
        else result.error("JS_WORKER_FAILED", "隔離 JS 執行失敗或逾時", null)
    }
    fun close() { finish(null) }
}
