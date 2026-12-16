package com.dickyr15.dtv

import android.content.Context
import android.graphics.Bitmap
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.view.PixelCopy
import android.view.Surface
import android.view.SurfaceHolder
import android.view.SurfaceView
import android.view.View
import io.flutter.plugin.common.BinaryMessenger
import io.flutter.plugin.common.MethodChannel
import io.flutter.plugin.common.StandardMessageCodec
import io.flutter.plugin.platform.PlatformView
import io.flutter.plugin.platform.PlatformViewFactory
import java.io.ByteArrayOutputStream
import kotlin.math.max
import kotlin.math.roundToInt

/** Candidate-only host for libmpv's direct Android Surface output. */
internal class DtvMpvSurfaceFactory(private val messenger: BinaryMessenger) :
    PlatformViewFactory(StandardMessageCodec.INSTANCE) {
    override fun create(context: Context, viewId: Int, args: Any?): PlatformView =
        DtvMpvSurfaceView(context, viewId, messenger)
}

private class DtvMpvSurfaceView(
    context: Context,
    viewId: Int,
    messenger: BinaryMessenger
) : PlatformView, SurfaceHolder.Callback {
    private val main = Handler(Looper.getMainLooper())
    private val channel = MethodChannel(messenger, "duanju/mpv-surface/$viewId")
    private val view = SurfaceView(context).apply {
        setZOrderOnTop(false)
        isFocusable = false
        isFocusableInTouchMode = false
        keepScreenOn = true
        importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
    }
    private var reference = 0L
    private var valid = false
    private var disposed = false
    private var copying = false

    init {
        view.holder.addCallback(this)
        channel.setMethodCallHandler { call, result ->
            when (call.method) {
                "acquire" -> {
                    if (disposed || !valid || !view.holder.surface.isValid ||
                        view.width <= 0 || view.height <= 0) {
                        result.success(null)
                    } else {
                        runCatching {
                            if (reference == 0L) {
                                reference = newReference(view.holder.surface)
                            }
                            check(reference != 0L)
                            mapOf("wid" to reference, "width" to view.width, "height" to view.height)
                        }.onSuccess { result.success(it) }
                            .onFailure { result.error("surface_reference", it.javaClass.simpleName, null) }
                    }
                }
                "snapshot" -> snapshot(result)
                "release" -> {
                    // Dart must first stop mpv and clear vo/wid. Never release
                    // an acquired jobject merely because the View was removed.
                    runCatching {
                        if (reference != 0L) deleteReference(reference)
                        reference = 0L
                        if (disposed) channel.setMethodCallHandler(null)
                    }.onSuccess { result.success(null) }
                        .onFailure { result.error("surface_release", it.javaClass.simpleName, null) }
                }
                else -> result.notImplemented()
            }
        }
    }

    // Reuse media_kit's pinned JNI helper, without introducing a second mpv
    // library or hard-wiring the app's Gradle classpath to a plugin subproject.
    private fun helper(): Class<*> =
        Class.forName("com.alexmercerind.mediakitandroidhelper.MediaKitAndroidHelper")

    private fun newReference(surface: Surface): Long =
        (helper().getMethod("newGlobalObjectRef", Any::class.java)
            .invoke(null, surface) as Number).toLong()

    private fun deleteReference(ref: Long) {
        helper().getMethod("deleteGlobalObjectRef", java.lang.Long.TYPE).invoke(null, ref)
    }

    override fun getView(): View = view
    override fun surfaceCreated(holder: SurfaceHolder) { valid = true }
    override fun surfaceChanged(holder: SurfaceHolder, format: Int, width: Int, height: Int) {
        valid = holder.surface.isValid
    }
    override fun surfaceDestroyed(holder: SurfaceHolder) {
        valid = false
        if (reference != 0L) channel.invokeMethod("surfaceLost", null)
    }

    // A small, infrequent PixelCopy snapshot supplies the optional portrait
    // blur in Flutter. The movie itself still uses direct hardware output.
    private fun snapshot(result: MethodChannel.Result) {
        if (Build.VERSION.SDK_INT < 26 || disposed || !valid ||
            reference == 0L || copying || view.width <= 0 || view.height <= 0 ||
            !view.holder.surface.isValid) {
            result.success(null)
            return
        }
        val scale = 160.0 / max(view.width, view.height)
        val bitmap = Bitmap.createBitmap(
            max(1, (view.width * scale).roundToInt()),
            max(1, (view.height * scale).roundToInt()),
            Bitmap.Config.ARGB_8888
        )
        copying = true
        try {
            PixelCopy.request(view, bitmap, { status ->
                try {
                    if (status == PixelCopy.SUCCESS && !disposed && valid) {
                        val bytes = ByteArrayOutputStream()
                        if (bitmap.compress(Bitmap.CompressFormat.JPEG, 70, bytes)) {
                            result.success(bytes.toByteArray())
                        } else result.success(null)
                    } else result.success(null)
                } catch (_: Exception) {
                    result.success(null)
                } finally {
                    copying = false
                    bitmap.recycle()
                }
            }, main)
        } catch (_: Exception) {
            copying = false
            bitmap.recycle()
            result.success(null)
        }
    }

    override fun dispose() {
        disposed = true
        valid = false
        view.holder.removeCallback(this)
        if (reference != 0L) {
            channel.invokeMethod("surfaceLost", null)
            // Retain the reference and channel for the Dart detach/release ack.
        } else channel.setMethodCallHandler(null)
    }
}
