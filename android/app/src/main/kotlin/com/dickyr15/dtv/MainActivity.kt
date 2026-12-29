package com.dickyr15.dtv

import io.flutter.embedding.android.FlutterActivity
import android.Manifest
import android.media.MediaScannerConnection
import android.app.UiModeManager
import android.app.ActivityManager
import android.app.PictureInPictureParams
import android.app.PendingIntent
import android.app.RemoteAction
import android.os.Build
import android.os.Environment
import android.os.Bundle
import android.os.BatteryManager
import android.os.PowerManager
import android.os.SystemClock
import android.content.BroadcastReceiver
import android.content.ContentValues
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.ActivityInfo
import android.content.pm.PackageManager
import android.content.res.Configuration
import android.graphics.Rect
import android.graphics.drawable.Icon
import android.net.ConnectivityManager
import android.net.wifi.WifiManager
import android.net.Uri
import android.util.Rational
import android.view.InputDevice
import android.view.MotionEvent
import android.view.View
import android.view.ViewGroup
import android.webkit.WebView
import android.view.WindowManager
import android.provider.MediaStore
import android.provider.Settings
import android.widget.Toast
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import androidx.annotation.ChecksSdkIntAtLeast
import androidx.core.content.FileProvider
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.embedding.engine.FlutterShellArgs
import io.flutter.plugin.common.MethodChannel
import java.util.concurrent.Executors
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec

private const val PICTURE_IN_PICTURE_ACTION = "com.dickyr15.dtv.PICTURE_IN_PICTURE_ACTION"

private data class PlayerPictureInPicture(
    val width: Int,
    val height: Int,
    val playing: Boolean,
    val hasPrevious: Boolean,
    val hasNext: Boolean,
    val autoEnter: Boolean
)

open class MainActivity : FlutterActivity() {
    private var headroomReadAt = 0L
    private var thermalHeadroom: Double? = null
    private var deviceChannel: MethodChannel? = null
    private var jsWorkerChannel: MethodChannel? = null
    private var jsWorkerClient: DtvJsWorkerClient? = null
    private var castMulticastLock: WifiManager.MulticastLock? = null
    private val cryptoExecutor = Executors.newSingleThreadExecutor()
    private var pictureInPicture: PlayerPictureInPicture? = null
    private var pictureInPictureReceiver: BroadcastReceiver? = null
    private var televisionMode = false
    private var pendingExportPlaybackLogText: String? = null
    private var pendingExportPlaybackLogPrefix: String = "DTV-playback-log"
    private var pendingExportPlaybackLogResult: MethodChannel.Result? = null
    private var pendingExportSettingsBackupContent: String? = null
    private var pendingExportSettingsBackupResult: MethodChannel.Result? = null
    private var pendingApkInstallPath: String? = null

    companion object {
        private const val EXPORT_PLAYBACK_LOG_PERMISSION_REQUEST = 7412
        private const val INSTALL_APK_PERMISSION_REQUEST = 7413
    }

    private fun canInstallApkPackages(): Boolean =
        Build.VERSION.SDK_INT < Build.VERSION_CODES.O ||
            packageManager.canRequestPackageInstalls()

    private fun launchApkInstaller(apk: File) {
        val uri = FileProvider.getUriForFile(
            this,
            "$packageName.fileprovider",
            apk
        )
        val intent = Intent(Intent.ACTION_VIEW).apply {
            setDataAndType(uri, "application/vnd.android.package-archive")
            addFlags(
                Intent.FLAG_ACTIVITY_NEW_TASK or
                    Intent.FLAG_GRANT_READ_URI_PERMISSION
            )
        }
        startActivity(intent)
    }

    @Suppress("DEPRECATION")
    override fun onActivityResult(
        requestCode: Int,
        resultCode: Int,
        data: Intent?
    ) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode != INSTALL_APK_PERMISSION_REQUEST) return

        val apkPath = pendingApkInstallPath
        pendingApkInstallPath = null
        val apk = apkPath?.let { File(it) }
        if (apk == null || !apk.isFile) {
            Toast.makeText(this, "更新 APK 不存在，請重新下載。", Toast.LENGTH_LONG).show()
            return
        }
        if (!canInstallApkPackages()) {
            Toast.makeText(
                this,
                "尚未允許 D TV 安裝應用程式；允許後返回即可接續安裝。",
                Toast.LENGTH_LONG
            ).show()
            return
        }
        runCatching { launchApkInstaller(apk) }.onFailure { error ->
            Toast.makeText(
                this,
                "無法開啟 Android 安裝程式：${error.message ?: "未知錯誤"}",
                Toast.LENGTH_LONG
            ).show()
        }
    }

    @Suppress("DEPRECATION")
    private fun displayDiagnosticInfo(): Map<String, Any> {
        val display = windowManager.defaultDisplay
        val mode = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) display.mode else null
        return mapOf(
            "refreshRateHz" to display.refreshRate.toDouble(),
            "modeId" to (mode?.modeId ?: -1),
            "width" to display.width,
            "height" to display.height
        )
    }

    @Suppress("DEPRECATION")
    private fun isTelevisionDevice(): Boolean {
        val configuration = resources.configuration
        val mode = (getSystemService(Context.UI_MODE_SERVICE) as? UiModeManager)?.currentModeType
            ?: (configuration.uiMode and Configuration.UI_MODE_TYPE_MASK)
        if (mode == Configuration.UI_MODE_TYPE_TELEVISION ||
            packageManager.hasSystemFeature(PackageManager.FEATURE_LEANBACK) ||
            packageManager.hasSystemFeature(PackageManager.FEATURE_LEANBACK_ONLY) ||
            packageManager.hasSystemFeature(PackageManager.FEATURE_TELEVISION) ||
            packageManager.hasSystemFeature("amazon.hardware.fire_tv")) {
            return true
        }
        if (mode == Configuration.UI_MODE_TYPE_CAR ||
            mode == Configuration.UI_MODE_TYPE_WATCH ||
            mode == Configuration.UI_MODE_TYPE_VR_HEADSET ||
            configuration.touchscreen != Configuration.TOUCHSCREEN_NOTOUCH ||
            packageManager.hasSystemFeature(PackageManager.FEATURE_TOUCHSCREEN) ||
            packageManager.hasSystemFeature(PackageManager.FEATURE_TELEPHONY) ||
            packageManager.hasSystemFeature(PackageManager.FEATURE_SENSOR_ACCELEROMETER) ||
            packageManager.hasSystemFeature(PackageManager.FEATURE_AUTOMOTIVE) ||
            packageManager.hasSystemFeature(PackageManager.FEATURE_WATCH) ||
            packageManager.hasSystemFeature(PackageManager.FEATURE_PC)) {
            return false
        }
        val remoteNavigation = configuration.navigation == Configuration.NAVIGATION_DPAD ||
            InputDevice.getDeviceIds().any { id ->
                val device = InputDevice.getDevice(id)
                device != null && !device.isVirtual && device.supportsSource(InputDevice.SOURCE_DPAD)
            }
        return remoteNavigation || packageManager.hasSystemFeature(PackageManager.FEATURE_LIVE_TV)
    }

    private fun readSystemProperty(name: String): String {
        return runCatching {
            val properties = Class.forName("android.os.SystemProperties")
            val getter = properties.getMethod("get", String::class.java)
            (getter.invoke(null, name) as? String).orEmpty()
        }.getOrDefault("")
    }

    private fun emulatorIndicators(): List<String> {
        val properties = mapOf(
            "ro.product.model" to readSystemProperty("ro.product.model"),
            "ro.product.manufacturer" to readSystemProperty("ro.product.manufacturer"),
            "ro.product.device" to readSystemProperty("ro.product.device"),
            "ro.product.name" to readSystemProperty("ro.product.name"),
            "ro.product.board" to readSystemProperty("ro.product.board"),
            "ro.hardware" to readSystemProperty("ro.hardware"),
            "ro.build.fingerprint" to readSystemProperty("ro.build.fingerprint")
        )
        val buildValues = (
            listOf(
                Build.FINGERPRINT,
                Build.MODEL,
                Build.MANUFACTURER,
                Build.HARDWARE,
                Build.PRODUCT,
                Build.BRAND,
                Build.DEVICE,
                Build.BOARD,
                Build.HOST
            ) + properties.values
        ).joinToString(" ").lowercase(Locale.ROOT)

        val emulatorMarkers = listOf(
            "generic",
            "emulator",
            "google_sdk",
            "sdk_gphone",
            "goldfish",
            "ranchu",
            "vbox86",
            "genymotion",
            "ldplayer",
            "leidian",
            "雷電",
            "雷电",
            "nox",
            "bluestacks",
            "mumu",
            "nemu",
            "droid4x",
            "ttvm",
            "tiantianvm",
            "andy"
        )
        val matched = emulatorMarkers.filter(buildValues::contains)
        val indicators = mutableListOf<String>()
        if (matched.isNotEmpty()) {
            indicators += "build:${matched.distinct().joinToString(",")}"
        }

        val qemu = readSystemProperty("ro.kernel.qemu")
        val bootQemu = readSystemProperty("ro.boot.qemu")
        val hardwareProperty = properties["ro.hardware"].orEmpty().lowercase(Locale.ROOT)
        if (qemu == "1") indicators += "ro.kernel.qemu"
        if (bootQemu == "1") indicators += "ro.boot.qemu"
        if (hardwareProperty in setOf("goldfish", "ranchu", "vbox86", "vbox86p", "nox", "nemu", "ttvm")) {
            indicators += "ro.hardware"
        }

        // LDPlayer versions commonly expose /ldinit even when Build.* values
        // are configured to imitate a physical Android phone.
        if (File("/ldinit").exists()) indicators += "/ldinit"
        if (File("/dev/qemu_pipe").exists()) indicators += "/dev/qemu_pipe"
        if (File("/dev/socket/qemud").exists()) indicators += "/dev/socket/qemud"
        return indicators.distinct()
    }

    private fun isEmulatorDevice(): Boolean = emulatorIndicators().isNotEmpty()

    private fun renderingPreferences() =
        getSharedPreferences("duanju_rendering", Context.MODE_PRIVATE)

    private fun compatibleRendering(): Boolean {
        val preferences = renderingPreferences()
        // Android TV defaults to Skia because some TV GPU/Surface combinations
        // can show audio without video under Impeller. Phones keep Impeller.
        // Migrate this default once; a later explicit switch choice is preserved.
        if (!preferences.getBoolean("compatibleRenderingDefaultMigratedV3", false)) {
            val migrated = isTelevisionDevice() ||
                preferences.getBoolean("compatibleRendering", false)
            preferences.edit()
                .putBoolean("compatibleRendering", migrated)
                .putBoolean("compatibleRenderingChoiceV2", true)
                .putBoolean("compatibleRenderingDefaultMigratedV3", true)
                .apply()
            return migrated
        }
        return preferences.getBoolean("compatibleRendering", isTelevisionDevice())
    }

    override fun getFlutterShellArgs(): FlutterShellArgs {
        val args = super.getFlutterShellArgs()
        // compatibleRendering() defaults Android TV to Skia and keeps phones
        // on Impeller unless the user explicitly enables compatibility rendering.
        if (compatibleRendering()) {
            args.add("--enable-impeller=false")
        }
        return args
    }

    private fun restartApplication() {
        startActivity(Intent.makeRestartActivityTask(ComponentName(this, MainActivity::class.java)))
        Runtime.getRuntime().exit(0)
    }

    override fun setRequestedOrientation(requestedOrientation: Int) {
        super.setRequestedOrientation(
            if (televisionMode) ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE else requestedOrientation
        )
    }

    private fun exportPlaybackLog(
        text: String,
        fileNamePrefix: String = "DTV-playback-log"
    ): Map<String, String> {
        val stamp = SimpleDateFormat("yyyyMMdd_HHmmss", Locale.US).format(Date())
        val safePrefix = fileNamePrefix.replace(Regex("[^A-Za-z0-9_-]"), "-").trim('-')
            .take(64).ifEmpty { "DTV-diagnostic" }
        val fileName = "${safePrefix}_$stamp.txt"

        // Android 9 and earlier use legacy public-storage access. These
        // releases do not expose MediaStore.Downloads / RELATIVE_PATH.
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
            val downloads = Environment.getExternalStoragePublicDirectory(
                Environment.DIRECTORY_DOWNLOADS
            )
            val directory = File(downloads, "D TV")
            if (!directory.exists() && !directory.mkdirs()) {
                throw IllegalStateException("無法建立 Download/D TV 資料夾")
            }
            val outputFile = File(directory, fileName)
            outputFile.writeText(text, Charsets.UTF_8)
            MediaScannerConnection.scanFile(
                this,
                arrayOf(outputFile.absolutePath),
                arrayOf("text/plain"),
                null
            )
            return mapOf("fileName" to fileName, "path" to "Download/D TV/$fileName")
        }

        // Android 10+ uses MediaStore and needs no broad storage permission.
        val values = ContentValues().apply {
            put(MediaStore.MediaColumns.DISPLAY_NAME, fileName)
            put(MediaStore.MediaColumns.MIME_TYPE, "text/plain")
            put(MediaStore.MediaColumns.RELATIVE_PATH, "${Environment.DIRECTORY_DOWNLOADS}/D-TV")
            put(MediaStore.MediaColumns.IS_PENDING, 1)
        }
        val uri = contentResolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
            ?: throw IllegalStateException("無法在下載資料夾建立日誌檔")
        try {
            val output = contentResolver.openOutputStream(uri)
                ?: throw IllegalStateException("無法寫入日誌檔")
            output.use {
                it.write(text.toByteArray(Charsets.UTF_8))
                it.flush()
            }
            val published = ContentValues().apply {
                put(MediaStore.MediaColumns.IS_PENDING, 0)
            }
            if (contentResolver.update(uri, published, null, null) <= 0) {
                throw IllegalStateException("無法完成日誌檔案儲存")
            }
            return mapOf("fileName" to fileName, "path" to "Download/D TV/$fileName")
        } catch (error: Exception) {
            contentResolver.delete(uri, null, null)
            throw error
        }
    }

    private fun exportSettingsBackup(content: String): Map<String, String> {
        val stamp = SimpleDateFormat("yyyyMMdd_HHmmss", Locale.US).format(Date())
        val fileName = "DTV-settings-backup_$stamp.json"

        // Android 9 and earlier need the existing public Downloads permission.
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
            val downloads = Environment.getExternalStoragePublicDirectory(
                Environment.DIRECTORY_DOWNLOADS
            )
            val directory = File(downloads, "D TV")
            if (!directory.exists() && !directory.mkdirs()) {
                throw IllegalStateException("無法建立 Download/D TV 資料夾")
            }
            val outputFile = File(directory, fileName)
            outputFile.writeText(content, Charsets.UTF_8)
            MediaScannerConnection.scanFile(
                this,
                arrayOf(outputFile.absolutePath),
                arrayOf("application/json"),
                null
            )
            return mapOf("fileName" to fileName, "path" to "Download/D TV/$fileName")
        }

        // Android 10+ can write straight to Downloads without opening a file picker.
        val values = ContentValues().apply {
            put(MediaStore.MediaColumns.DISPLAY_NAME, fileName)
            put(MediaStore.MediaColumns.MIME_TYPE, "application/json")
            put(MediaStore.MediaColumns.RELATIVE_PATH, "${Environment.DIRECTORY_DOWNLOADS}/D-TV")
            put(MediaStore.MediaColumns.IS_PENDING, 1)
        }
        val uri = contentResolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
            ?: throw IllegalStateException("無法在下載資料夾建立設定備份")
        try {
            val output = contentResolver.openOutputStream(uri)
                ?: throw IllegalStateException("無法寫入設定備份")
            output.use {
                it.write(content.toByteArray(Charsets.UTF_8))
                it.flush()
            }
            val published = ContentValues().apply {
                put(MediaStore.MediaColumns.IS_PENDING, 0)
            }
            if (contentResolver.update(uri, published, null, null) <= 0) {
                throw IllegalStateException("無法完成設定備份儲存")
            }
            return mapOf("fileName" to fileName, "path" to "Download/D TV/$fileName")
        } catch (error: Exception) {
            contentResolver.delete(uri, null, null)
            throw error
        }
    }

    private fun handleExportSettingsBackup(content: String, result: MethodChannel.Result) {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q &&
            checkSelfPermission(Manifest.permission.WRITE_EXTERNAL_STORAGE) !=
                PackageManager.PERMISSION_GRANTED
        ) {
            if (pendingExportPlaybackLogResult != null ||
                pendingExportSettingsBackupResult != null
            ) {
                result.error("export_in_progress", "匯出作業正在等待儲存權限確認", null)
                return
            }
            pendingExportSettingsBackupContent = content
            pendingExportSettingsBackupResult = result
            requestPermissions(
                arrayOf(Manifest.permission.WRITE_EXTERNAL_STORAGE),
                EXPORT_PLAYBACK_LOG_PERMISSION_REQUEST
            )
            return
        }
        try {
            result.success(exportSettingsBackup(content))
        } catch (error: Exception) {
            result.error(
                "settings_backup_export_failed",
                "匯出設定備份失敗：${error.message ?: "未知錯誤"}",
                null
            )
        }
    }

    private fun handleExportPlaybackLog(
        text: String,
        fileNamePrefix: String,
        result: MethodChannel.Result
    ) {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q &&
            checkSelfPermission(Manifest.permission.WRITE_EXTERNAL_STORAGE) !=
                PackageManager.PERMISSION_GRANTED
        ) {
            if (pendingExportPlaybackLogResult != null ||
                pendingExportSettingsBackupResult != null
            ) {
                result.error("export_in_progress", "匯出作業正在等待儲存權限確認", null)
                return
            }
            pendingExportPlaybackLogText = text
            pendingExportPlaybackLogPrefix = fileNamePrefix
            pendingExportPlaybackLogResult = result
            requestPermissions(
                arrayOf(Manifest.permission.WRITE_EXTERNAL_STORAGE),
                EXPORT_PLAYBACK_LOG_PERMISSION_REQUEST
            )
            return
        }

        try {
            result.success(exportPlaybackLog(text, fileNamePrefix))
        } catch (error: Exception) {
            result.error(
                "export_failed",
                "匯出失敗：${error.message ?: "未知錯誤"}",
                null
            )
        }
    }

    override fun onRequestPermissionsResult(
        requestCode: Int,
        permissions: Array<out String>,
        grantResults: IntArray
    ) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (requestCode != EXPORT_PLAYBACK_LOG_PERMISSION_REQUEST) return

        val backupResult = pendingExportSettingsBackupResult
        val backupContent = pendingExportSettingsBackupContent
        pendingExportSettingsBackupResult = null
        pendingExportSettingsBackupContent = null
        if (backupResult != null && backupContent != null) {
            if (grantResults.firstOrNull() != PackageManager.PERMISSION_GRANTED) {
                backupResult.error(
                    "storage_permission_denied",
                    "需要允許儲存空間權限，才能將設定備份匯出到 Download/D TV。",
                    null
                )
                return
            }
            try {
                backupResult.success(exportSettingsBackup(backupContent))
            } catch (error: Exception) {
                backupResult.error(
                    "settings_backup_export_failed",
                    "匯出設定備份失敗：${error.message ?: "未知錯誤"}",
                    null
                )
            }
            return
        }

        val pendingResult = pendingExportPlaybackLogResult
        val pendingText = pendingExportPlaybackLogText
        val pendingPrefix = pendingExportPlaybackLogPrefix
        pendingExportPlaybackLogResult = null
        pendingExportPlaybackLogText = null
        pendingExportPlaybackLogPrefix = "DTV-playback-log"
        if (pendingResult == null || pendingText == null) return

        if (grantResults.firstOrNull() != PackageManager.PERMISSION_GRANTED) {
            pendingResult.error(
                "storage_permission_denied",
                "需要允許儲存空間權限，才能將 TXT 匯出到 Download/D TV。",
                null
            )
            return
        }
        try {
            pendingResult.success(exportPlaybackLog(pendingText, pendingPrefix))
        } catch (error: Exception) {
            pendingResult.error(
                "export_failed",
                "匯出失敗：${error.message ?: "未知錯誤"}",
                null
            )
        }
    }

    private fun playbackPower(): Map<String, Any?> {
        val power = getSystemService(Context.POWER_SERVICE) as? PowerManager
        val activity = getSystemService(Context.ACTIVITY_SERVICE) as? ActivityManager
        val battery = registerReceiver(null, IntentFilter(Intent.ACTION_BATTERY_CHANGED))
        val now = SystemClock.elapsedRealtime()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R &&
            (headroomReadAt == 0L || now - headroomReadAt >= 10000L)) {
            headroomReadAt = now
            thermalHeadroom = runCatching {
                power?.getThermalHeadroom(0)?.toDouble()?.takeIf { it.isFinite() }
            }.getOrNull()
        }
        val thermalStatus = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            power?.currentThermalStatus ?: PowerManager.THERMAL_STATUS_NONE
        } else 0
        return mapOf(
            "batterySaver" to (power?.isPowerSaveMode ?: false),
            "onBattery" to ((battery?.getIntExtra(BatteryManager.EXTRA_PLUGGED, -1) ?: -1) <= 0),
            "thermalStatus" to thermalStatus,
            "headroom" to thermalHeadroom,
            "lowMemory" to (activity?.isLowRamDevice ?: true),
            "gles" to (activity?.deviceConfigurationInfo?.reqGlEsVersion ?: 0)
        )
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        televisionMode = if (savedInstanceState?.containsKey("duanju.televisionMode") == true) {
            savedInstanceState.getBoolean("duanju.televisionMode")
        } else isTelevisionDevice()
        // Apply TV orientation before Activity/Flutter creates its first window.
        // Setting it only after super.onCreate() lets Android briefly show the
        // default portrait frame on devices that report their orientation late.
        if (televisionMode) {
            requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
        }
        super.onCreate(savedInstanceState)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            window.isNavigationBarContrastEnforced = false
            window.isStatusBarContrastEnforced = false
        }
    }

    override fun onResume() {
        super.onResume()
        if (televisionMode) requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
    }

    override fun onSaveInstanceState(outState: Bundle) {
        outState.putBoolean("duanju.televisionMode", televisionMode)
        super.onSaveInstanceState(outState)
    }

    private fun deriveProfilePinHash(pin: String, salt: String): String {
        val mac = Mac.getInstance("HmacSHA256")
        mac.init(SecretKeySpec(pin.toByteArray(Charsets.UTF_8), "HmacSHA256"))
        val block = salt.toByteArray(Charsets.UTF_8) + byteArrayOf(0, 0, 0, 1)
        var value = mac.doFinal(block)
        val derived = value.copyOf()
        // Match the existing Dart PBKDF2-HMAC-SHA256 derivation exactly:
        // 120,000 iterations, UTF-8 password/salt, one 32-byte output block.
        repeat(119999) {
            value = mac.doFinal(value)
            for (index in derived.indices) {
                derived[index] = (derived[index].toInt() xor value[index].toInt()).toByte()
            }
        }
        return derived.joinToString("") { "%02x".format(it.toInt() and 0xff) }
    }

    // TV mouse mode: dispatch a real touch tap into the visible
    // WebView at a normalized position, so the user's own tick on a
    // cross-origin verification checkbox actually lands (JS clicks
    // stop at the iframe element). The user aims and confirms;
    // nothing here solves the challenge.
    private fun dispatchWebViewTap(fx: Double, fy: Double): Boolean {
        val root = window?.decorView ?: return false
        var best: WebView? = null
        var bestArea = 0L
        fun visit(view: View) {
            if (view is WebView && view.visibility == View.VISIBLE &&
                view.width > 0 && view.height > 0 && view.isShown
            ) {
                val area = view.width.toLong() * view.height.toLong()
                if (area > bestArea) {
                    bestArea = area
                    best = view
                }
            }
            if (view is ViewGroup) {
                for (i in 0 until view.childCount) visit(view.getChildAt(i))
            }
        }
        visit(root)
        val webView = best ?: return false
        val x = (fx.coerceIn(0.0, 1.0) * webView.width).toFloat()
        val y = (fy.coerceIn(0.0, 1.0) * webView.height).toFloat()
        val downTime = SystemClock.uptimeMillis()
        fun event(action: Int, time: Long): MotionEvent =
            MotionEvent.obtain(downTime, time, action, x, y, 0).apply {
                source = InputDevice.SOURCE_TOUCHSCREEN
            }
        webView.requestFocus()
        val hover = event(MotionEvent.ACTION_HOVER_MOVE, downTime)
        webView.dispatchGenericMotionEvent(hover)
        hover.recycle()
        val down = event(MotionEvent.ACTION_DOWN, downTime)
        val handled = webView.dispatchTouchEvent(down)
        down.recycle()
        webView.postDelayed({
            val up = event(
                MotionEvent.ACTION_UP,
                SystemClock.uptimeMillis()
            )
            webView.dispatchTouchEvent(up)
            up.recycle()
        }, 90)
        return handled
    }

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        flutterEngine.platformViewsController.registry.registerViewFactory(
            "duanju/mpv-surface", DtvMpvSurfaceFactory(flutterEngine.dartExecutor.binaryMessenger)
        )
        jsWorkerClient = DtvJsWorkerClient(applicationContext)
        jsWorkerChannel = MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "duanju/js-worker").also { channel ->
            channel.setMethodCallHandler { call, result ->
                val request = call.arguments as? String
                if (call.method != "evaluate") result.notImplemented()
                else if (request == null) result.error("JS_REQUEST", "JS 工作輸入無效", null)
                else jsWorkerClient?.evaluate(request, result, channel) ?: result.error("JS_WORKER", "JS 工作程序未就緒", null)
            }
        }
        deviceChannel = MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "duanju/device")
            .also { channel ->
                registerPictureInPictureReceiver()
                channel.setMethodCallHandler { call, result ->
                    when (call.method) {
                        "dispatchWebViewTap" -> {
                            val fx = call.argument<Double>("x")
                            val fy = call.argument<Double>("y")
                            if (fx == null || fy == null) {
                                result.success(false)
                            } else {
                                result.success(dispatchWebViewTap(fx, fy))
                            }
                        }
                        "acquireCastMulticastLock" -> {
                            runCatching {
                                val wifi = getSystemService(Context.WIFI_SERVICE) as WifiManager
                                val lock = castMulticastLock ?: wifi.createMulticastLock("dtv-dlna-discovery").apply {
                                    setReferenceCounted(false)
                                }
                                if (!lock.isHeld) lock.acquire()
                                castMulticastLock = lock
                            }.onSuccess {
                                result.success(true)
                            }.onFailure { error ->
                                result.error("multicast_lock_failed", "無法啟用 DLNA 裝置搜尋：${error.message}", null)
                            }
                        }
                        "releaseCastMulticastLock" -> {
                            runCatching {
                                castMulticastLock?.takeIf { it.isHeld }?.release()
                                castMulticastLock = null
                            }.onSuccess {
                                result.success(null)
                            }.onFailure { error ->
                                result.error("multicast_unlock_failed", "無法釋放 DLNA 搜尋資源：${error.message}", null)
                            }
                        }
                        "deriveProfilePinHash" -> {
                            val pin = call.argument<String>("pin")
                            val salt = call.argument<String>("salt")
                            if (pin == null || salt == null) {
                                result.error("invalid_pin", "密碼驗證資料無效", null)
                            } else {
                                cryptoExecutor.execute {
                                    val hash = runCatching { deriveProfilePinHash(pin, salt) }
                                    runOnUiThread {
                                        hash.onSuccess { result.success(it) }
                                            .onFailure { error ->
                                                result.error("pin_hash_failed", error.message, null)
                                            }
                                    }
                                }
                            }
                        }
                        "deviceInfo" -> {
                            val packageInfo = packageManager.getPackageInfo(packageName, 0)
                            val versionName = packageInfo.versionName.orEmpty()
                            // Keep the user-facing version stable; Android versionCode
                            // remains an independent, monotonically increasing build identifier.
                            val displayVersion = versionName.ifBlank { "未知版本" }
                            val emulatorSignals = emulatorIndicators()
                            result.success(
                                mapOf(
                                    "television" to isTelevisionDevice(),
                                    "emulator" to emulatorSignals.isNotEmpty(),
                                    "emulatorIndicators" to emulatorSignals,
                                    "version" to displayVersion
                                )
                            )
                        }
                        "playbackExitHistory" -> {
                            if (Build.VERSION.SDK_INT < 30) {
                                result.success(emptyList<Map<String, Any>>())
                            } else {
                                runCatching {
                                    val manager = getSystemService(Context.ACTIVITY_SERVICE) as ActivityManager
                                    val prefs = getSharedPreferences("dtv_exit_diagnostics", MODE_PRIVATE)
                                    val lastSeen = prefs.getLong("last_seen", 0L)
                                    val cutoff = System.currentTimeMillis() - 7L * 24 * 60 * 60 * 1000
                                    val exits = manager.getHistoricalProcessExitReasons(packageName, 0, 12)
                                        .filter { it.processName == packageName && it.timestamp > lastSeen &&
                                            it.timestamp >= cutoff }
                                        .sortedBy { it.timestamp }
                                    val items = exits.map { info ->
                                        val reason = when (info.reason) {
                                            android.app.ApplicationExitInfo.REASON_CRASH_NATIVE -> "native_crash"
                                            android.app.ApplicationExitInfo.REASON_CRASH -> "java_crash"
                                            android.app.ApplicationExitInfo.REASON_ANR -> "anr"
                                            android.app.ApplicationExitInfo.REASON_LOW_MEMORY -> "low_memory"
                                            android.app.ApplicationExitInfo.REASON_SIGNALED -> "signaled"
                                            android.app.ApplicationExitInfo.REASON_USER_REQUESTED -> "user_requested"
                                            else -> "reason_${info.reason}"
                                        }
                                        mapOf(
                                            "reason" to reason,
                                            "status" to info.status,
                                            "timestamp" to info.timestamp,
                                            "importance" to info.importance,
                                            "pssKb" to info.pss
                                        )
                                    }
                                    if (exits.isNotEmpty()) {
                                        prefs.edit().putLong("last_seen", exits.last().timestamp).apply()
                                    }
                                    items
                                }.onSuccess { result.success(it) }
                                    .onFailure { result.success(emptyList<Map<String, Any>>()) }
                            }
                        }
                        "nativeSurfaceExperimentAvailable" -> {
                            result.success(Build.VERSION.SDK_INT >= 26 &&
                                isTelevisionDevice() && emulatorIndicators().isEmpty())
                        }
                        "displayInfo" -> {
                            result.success(displayDiagnosticInfo())
                        }
                        "playbackMemoryInfo" -> {
                            val manager = getSystemService(Context.ACTIVITY_SERVICE) as? ActivityManager
                            if (manager == null) {
                                result.success(null)
                            } else {
                                val memory = ActivityManager.MemoryInfo()
                                manager.getMemoryInfo(memory)
                                result.success(mapOf(
                                    "totalBytes" to memory.totalMem,
                                    "availableBytes" to memory.availMem,
                                    "lowMemory" to memory.lowMemory,
                                    "lowRamDevice" to manager.isLowRamDevice,
                                    "pssBytes" to android.os.Debug.getPss() * 1024L
                                ))
                            }
                        }
                        "openExternalUrl" -> {
                            val rawUrl = call.argument<String>("url")
                            val uri = runCatching { Uri.parse(rawUrl.orEmpty()) }.getOrNull()
                            if (uri == null ||
                                (uri.scheme?.lowercase() != "http" &&
                                    uri.scheme?.lowercase() != "https") ||
                                uri.host.isNullOrBlank()) {
                                result.error("invalid_url", "更新網址無效", null)
                            } else {
                                runCatching {
                                    startActivity(
                                        Intent(Intent.ACTION_VIEW, uri).addFlags(
                                            Intent.FLAG_ACTIVITY_NEW_TASK
                                        )
                                    )
                                }.onSuccess {
                                    result.success(null)
                                }.onFailure { error ->
                                    result.error(
                                        "cannot_open_url",
                                        error.message ?: "無法開啟更新頁面",
                                        null
                                    )
                                }
                            }
                        }
                        "installApk" -> {
                            val apkPath = call.argument<String>("path")
                            val apk = apkPath?.let { File(it) }
                            if (apk == null || !apk.isFile ||
                                !apk.extension.equals("apk", ignoreCase = true)
                            ) {
                                result.error("invalid_apk", "下載的 APK 檔案無效", null)
                            } else {
                                runCatching {
                                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O &&
                                        !canInstallApkPackages()
                                    ) {
                                        // Android 8+ requires a per-app "install unknown apps"
                                        // grant. Keep the downloaded APK in cache and resume the
                                        // installer when the user returns from system settings.
                                        pendingApkInstallPath = apk.absolutePath
                                        val permissionIntent = Intent(
                                            Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                                            Uri.parse("package:$packageName")
                                        )
                                        startActivityForResult(
                                            permissionIntent,
                                            INSTALL_APK_PERMISSION_REQUEST
                                        )
                                    } else {
                                        launchApkInstaller(apk)
                                    }
                                }.onSuccess {
                                    result.success(null)
                                }.onFailure { error ->
                                    pendingApkInstallPath = null
                                    result.error(
                                        "apk_install_failed",
                                        error.message ?: "無法開啟 Android 安裝程式",
                                        null
                                    )
                                }
                            }
                        }
                        "setTelevisionMode" -> {
                            val enabled = call.argument<Boolean>("enabled")
                            if (enabled == null) {
                                result.error("invalid_display_mode", "缺少電視模式狀態", null)
                            } else {
                                val changed = televisionMode != enabled
                                televisionMode = enabled
                                if (enabled || changed) {
                                    requestedOrientation = if (enabled) {
                                        ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
                                    } else ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
                                }
                                result.success(null)
                            }
                        }
                        "exportPlaybackLog" -> {
                            val text = call.argument<String>("text")
                            if (text.isNullOrBlank()) {
                                result.error("empty_log", "沒有可匯出的日誌內容", null)
                            } else {
                                handleExportPlaybackLog(text, "DTV-playback-log", result)
                            }
                        }
                        "exportDiagnosticText" -> {
                            val text = call.argument<String>("text")
                            val prefix = call.argument<String>("fileNamePrefix")
                                ?.replace(Regex("[^A-Za-z0-9_-]"), "-")
                                ?.trim('-')
                                ?.take(64)
                                ?.takeIf { it.isNotEmpty() }
                                ?: "DTV-diagnostic"
                            if (text.isNullOrBlank()) {
                                result.error("empty_diagnostic", "沒有可匯出的診斷資訊", null)
                            } else {
                                handleExportPlaybackLog(text, prefix, result)
                            }
                        }
                        "exportSettingsBackup" -> {
                            val content = call.argument<String>("content")
                            if (content.isNullOrBlank()) {
                                result.error("empty_settings_backup", "沒有可匯出的設定備份內容", null)
                            } else {
                                handleExportSettingsBackup(content, result)
                            }
                        }
                        "playbackPower" -> result.success(runCatching { playbackPower() }.getOrNull())
                        "systemAccentColor" -> {
                            if (Build.VERSION.SDK_INT < Build.VERSION_CODES.S) {
                                result.success(null)
                            } else {
                                val resourceId = resources.getIdentifier(
                                    "system_accent1_500",
                                    "color",
                                    "android"
                                )
                                val color = if (resourceId != 0) {
                                    runCatching { resources.getColor(resourceId) }.getOrNull()
                                } else null
                                result.success(color)
                            }
                        }
                        "compatibleRendering" -> result.success(compatibleRendering())
                        "setCompatibleRendering" -> {
                            val enabled = call.argument<Boolean>("enabled")
                            if (enabled == null) {
                                result.error("invalid_rendering_mode", "缺少相容渲染模式狀態", null)
                            } else if (!renderingPreferences().edit()
                                    .putBoolean("compatibleRendering", enabled)
                                    .putBoolean("compatibleRenderingChoiceV2", true)
                                    .putBoolean("compatibleRenderingDefaultMigratedV3", true)
                                    .commit()) {
                                result.error("rendering_mode_not_saved", "相容渲染模式未能儲存", null)
                            } else {
                                result.success(null)
                                restartApplication()
                            }
                        }
                        "systemProxy" -> {
                            val connection = getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
                            val proxy = connection.defaultProxy
                            val host = proxy?.host.orEmpty()
                            val address = if (host.isNotEmpty() && (proxy?.port ?: 0) > 0) {
                                "http://${if (host.contains(':')) "[$host]" else host}:${proxy!!.port}"
                            } else ""
                            result.success(mapOf(
                                "http" to address,
                                "https" to address,
                                "bypass" to (proxy?.exclusionList?.toList() ?: emptyList<String>()),
                                "pac" to (proxy != null && proxy.pacFileUrl != Uri.EMPTY)
                            ))
                        }
                        "pictureInPictureStatus" -> result.success(pictureInPictureStatus())
                        "enterPictureInPicture" -> {
                            val width = call.argument<Int>("width") ?: 16
                            val height = call.argument<Int>("height") ?: 9
                            result.success(enterPlayerPictureInPicture(
                                width,
                                height,
                                call.argument<Int>("left"),
                                call.argument<Int>("top"),
                                call.argument<Int>("right"),
                                call.argument<Int>("bottom")
                            ))
                        }
                        "updatePictureInPicture" -> {
                            pictureInPicture = if (call.arguments == null) null else PlayerPictureInPicture(
                                call.argument<Int>("width") ?: 16,
                                call.argument<Int>("height") ?: 9,
                                call.argument<Boolean>("playing") ?: false,
                                call.argument<Boolean>("hasPrevious") ?: false,
                                call.argument<Boolean>("hasNext") ?: false,
                                call.argument<Boolean>("autoEnter") ?: false
                            )
                            if (pictureInPictureSupported()) {
                                runCatching { setPictureInPictureParams(pictureInPictureParams()) }
                            }
                            result.success(null)
                        }
                        "getBrightness" -> {
                            val lp = window.attributes
                            val current = if (lp.screenBrightness >= 0f) {
                                lp.screenBrightness.toDouble()
                            } else {
                                try {
                                    val sys = Settings.System.getInt(
                                        contentResolver,
                                        Settings.System.SCREEN_BRIGHTNESS
                                    )
                                    (sys / 255.0).coerceIn(0.0, 1.0)
                                } catch (e: Exception) {
                                    0.5
                                }
                            }
                            result.success(current)
                        }
                        "setBrightness" -> {
                            val value = call.argument<Double>("brightness")?.toFloat()
                            if (value != null) {
                                val lp = window.attributes
                                lp.screenBrightness = value.coerceIn(0.01f, 1.0f)
                                window.attributes = lp
                                result.success(true)
                            } else {
                                result.error("invalid_arg", "缺少亮度數值", null)
                            }
                        }
                        "resetBrightness" -> {
                            val lp = window.attributes
                            lp.screenBrightness = WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_NONE
                            window.attributes = lp
                            result.success(true)
                        }
                        "openExternalPlayer" -> {
                            val url = call.argument<String>("url")
                            val title = call.argument<String>("title") ?: "短劇"
                            if (!url.isNullOrEmpty()) {
                                try {
                                    val intent = Intent(Intent.ACTION_VIEW).apply {
                                        setDataAndType(Uri.parse(url), "video/*")
                                        putExtra("title", title)
                                        putExtra("return_result", true)
                                        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                                    }
                                    startActivity(intent)
                                    result.success(true)
                                } catch (e: Exception) {
                                    result.error("no_player", "未找到外部播放器: ${e.message}", null)
                                }
                            } else {
                                result.error("invalid_url", "播放地址為空", null)
                            }
                        }
                        else -> result.notImplemented()
                    }
                }
            }
    }

    @ChecksSdkIntAtLeast(api = Build.VERSION_CODES.O)
    private fun pictureInPictureSupported(): Boolean {
        return Build.VERSION.SDK_INT >= Build.VERSION_CODES.O &&
            packageManager.hasSystemFeature(PackageManager.FEATURE_PICTURE_IN_PICTURE)
    }

    private fun pictureInPictureStatus(): Map<String, Any> {
        return mapOf(
            "supported" to pictureInPictureSupported(),
            "active" to (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N && isInPictureInPictureMode)
        )
    }

    private fun enterPlayerPictureInPicture(
        width: Int,
        height: Int,
        left: Int?,
        top: Int?,
        right: Int?,
        bottom: Int?
    ): Map<String, Any> {
        if (!pictureInPictureSupported()) return pictureInPictureStatus()
        val safeWidth = width.coerceIn(1, 10000)
        val safeHeight = height.coerceIn(1, 10000)
        pictureInPicture = pictureInPicture?.copy(width = safeWidth, height = safeHeight)
            ?: PlayerPictureInPicture(safeWidth, safeHeight, true, false, false, false)
        return runCatching {
            val sourceRect = if (left != null && top != null && right != null && bottom != null &&
                right > left && bottom > top) Rect(left, top, right, bottom) else null
            val entered = enterPictureInPictureMode(pictureInPictureParams(sourceRect))
            pictureInPictureStatus() + ("requested" to entered)
        }.getOrElse { pictureInPictureStatus() }
    }

    @androidx.annotation.RequiresApi(Build.VERSION_CODES.O)
    private fun pictureInPictureParams(sourceRect: Rect? = null): PictureInPictureParams {
        val state = pictureInPicture
        val builder = PictureInPictureParams.Builder()
        if (state != null) {
            builder.setAspectRatio(Rational(state.width.coerceIn(1, 10000), state.height.coerceIn(1, 10000)))
            builder.setActions(listOf(
                pictureInPictureAction(1, "previous", R.drawable.dtv_pip_previous, "上一集", state.hasPrevious),
                pictureInPictureAction(2, "toggle", if (state.playing) R.drawable.dtv_pip_pause else R.drawable.dtv_pip_play, if (state.playing) "暫停" else "播放", true),
                pictureInPictureAction(3, "next", R.drawable.dtv_pip_next, "下一集", state.hasNext)
            ))
        } else {
            builder.setActions(emptyList())
        }
        if (sourceRect != null) builder.setSourceRectHint(sourceRect)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            builder.setAutoEnterEnabled(state?.autoEnter == true)
        }
        return builder.build()
    }

    @androidx.annotation.RequiresApi(Build.VERSION_CODES.O)
    private fun pictureInPictureAction(
        requestCode: Int,
        action: String,
        iconResource: Int,
        title: String,
        enabled: Boolean
    ): RemoteAction {
        val intent = Intent(PICTURE_IN_PICTURE_ACTION)
            .setPackage(packageName)
            .putExtra("action", action)
        val pendingIntent = PendingIntent.getBroadcast(
            this, requestCode, intent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
        return RemoteAction(Icon.createWithResource(this, iconResource), title, title, pendingIntent)
            .apply { isEnabled = enabled }
    }

    @Suppress("DEPRECATION")
    private fun registerPictureInPictureReceiver() {
        if (pictureInPictureReceiver != null) return
        val receiver = object : BroadcastReceiver() {
            override fun onReceive(context: Context?, intent: Intent?) {
                val action = intent?.getStringExtra("action") ?: return
                deviceChannel?.invokeMethod("pictureInPictureAction", mapOf("action" to action))
            }
        }
        pictureInPictureReceiver = receiver
        val filter = IntentFilter(PICTURE_IN_PICTURE_ACTION)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            registerReceiver(receiver, filter, Context.RECEIVER_NOT_EXPORTED)
        } else {
            registerReceiver(receiver, filter)
        }
    }

    override fun onUserLeaveHint() {
        super.onUserLeaveHint()
        val state = pictureInPicture
        if (state?.autoEnter != true || !pictureInPictureSupported()) return
        deviceChannel?.invokeMethod("pictureInPicturePending", null)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) return
        val entered = runCatching { enterPictureInPictureMode(pictureInPictureParams()) }.getOrDefault(false)
        if (!entered) deviceChannel?.invokeMethod("pictureInPictureChanged", mapOf("active" to false))
    }

    override fun onPictureInPictureModeChanged(
        isInPictureInPictureMode: Boolean,
        newConfig: Configuration
    ) {
        super.onPictureInPictureModeChanged(isInPictureInPictureMode, newConfig)
        deviceChannel?.invokeMethod(
            "pictureInPictureChanged",
            mapOf("active" to isInPictureInPictureMode)
        )
    }

    override fun cleanUpFlutterEngine(flutterEngine: FlutterEngine) {
        pictureInPictureReceiver?.let { receiver -> runCatching { unregisterReceiver(receiver) } }
        pictureInPictureReceiver = null
        pictureInPicture = null
        runCatching {
            castMulticastLock?.takeIf { it.isHeld }?.release()
            castMulticastLock = null
        }
        jsWorkerChannel?.setMethodCallHandler(null)
        jsWorkerChannel = null
        jsWorkerClient?.close()
        jsWorkerClient = null
        deviceChannel?.setMethodCallHandler(null)
        deviceChannel = null
        cryptoExecutor.shutdownNow()
        super.cleanUpFlutterEngine(flutterEngine)
    }
}
