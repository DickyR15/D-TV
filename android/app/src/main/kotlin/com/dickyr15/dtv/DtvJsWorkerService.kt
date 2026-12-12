package com.dickyr15.dtv

import android.app.Service
import android.content.Intent
import android.os.Bundle
import android.os.Handler
import android.os.HandlerThread
import android.os.IBinder
import android.os.Message
import android.os.Messenger
import android.os.Looper
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
import androidx.annotation.Keep

/** One isolated UID/process. No application data or Internet permission. */
class DtvJsWorkerService : Service() {
    private external fun nativeEvaluate(input: ByteArray): ByteArray?
    private val thread = HandlerThread("dtv-js-worker")
    private lateinit var endpoint: Messenger
    private var currentReply: Messenger? = null

    // JNI calls this synchronously on the worker thread. Replies arrive on
    // the isolated process main looper, so the JS thread can wait safely.
    @Keep
    private fun fetchForWorker(input: ByteArray): ByteArray? {
        val target = currentReply ?: return null
        if (input.isEmpty() || input.size > 16 * 1024) return null
        val done = CountDownLatch(1)
        val response = AtomicReference<ByteArray?>()
        val reply = Messenger(Handler(Looper.getMainLooper()) { message ->
            if (message.what == 4) response.set(message.data.getByteArray("httpResult"))
            done.countDown()
            true
        })
        val request = Message.obtain(null, 3)
        request.replyTo = reply
        request.data = Bundle().apply { putByteArray("httpRequest", input) }
        if (runCatching { target.send(request) }.isFailure) return null
        return if (done.await(5, TimeUnit.SECONDS)) response.get()?.takeIf { it.size <= 512 * 1024 } else null
    }

    override fun onCreate() {
        super.onCreate()
        System.loadLibrary("duanju_core")
        thread.start()
        endpoint = Messenger(Handler(thread.looper) { message ->
            val input = message.data.getByteArray("request")
            val output = if (input != null && input.isNotEmpty() && input.size <= 1024 * 1024) {
                currentReply = message.replyTo
                try { runCatching { nativeEvaluate(input) }.getOrNull() }
                finally { currentReply = null }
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
