package com.dickyr15.dtv

import android.app.Service
import android.content.Intent
import android.os.Bundle
import android.os.Handler
import android.os.HandlerThread
import android.os.IBinder
import android.os.Message
import android.os.Messenger

/** One isolated UID/process. No application data or Internet permission. */
class DtvJsWorkerService : Service() {
    private external fun nativeEvaluate(input: ByteArray): ByteArray?
    private val thread = HandlerThread("dtv-js-worker")
    private lateinit var endpoint: Messenger

    override fun onCreate() {
        super.onCreate()
        System.loadLibrary("duanju_core")
        thread.start()
        endpoint = Messenger(Handler(thread.looper) { message ->
            val input = message.data.getByteArray("request")
            val output = if (input != null && input.isNotEmpty() && input.size <= 1024 * 1024) {
                runCatching { nativeEvaluate(input) }.getOrNull()
            } else null
            val response = Message.obtain(null, 2)
            response.data = Bundle().apply {
                if (output != null && output.size <= 256 * 1024) putByteArray("result", output)
            }
            runCatching { message.replyTo?.send(response) }
            true
        })
    }
    override fun onBind(intent: Intent?): IBinder = endpoint.binder
    override fun onDestroy() {
        thread.quitSafely()
        super.onDestroy()
    }
}
