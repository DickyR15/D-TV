import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:archive/archive_io.dart';
import 'package:crypto/crypto.dart';
import 'package:package_info_plus/package_info_plus.dart';
import 'package:path/path.dart' as path;
import 'package:path_provider/path_provider.dart';

class AppUpdateAsset {
  const AppUpdateAsset({
    required this.name,
    required this.downloadUrl,
    this.size = 0,
    this.sha256,
  });

  final String name;
  final String downloadUrl;
  final int size;
  final String? sha256;
}

class AppUpdateInfo {
  const AppUpdateInfo({
    required this.version,
    required this.title,
    required this.releaseUrl,
    this.notes = '',
    this.publishedAt,
    this.assets = const [],
  });

  final String version;
  final String title;
  final String releaseUrl;
  final String notes;
  final DateTime? publishedAt;
  final List<AppUpdateAsset> assets;

  AppUpdateAsset? assetForPlatform(String operatingSystem) {
    final suffixes = switch (operatingSystem.toLowerCase()) {
      'android' => const ['-android.apk', '-android-universal.apk'],
      'windows' => const ['-windows-portable.zip'],
      'macos' => const ['-macos.dmg'],
      'ios' => const ['-ios.ipa'],
      _ => const <String>[],
    };
    for (final asset in assets) {
      final name = asset.name.toLowerCase();
      if (suffixes.any(name.endsWith)) return asset;
    }
    return null;
  }

  AppUpdateAsset? get windowsUpdaterAsset {
    for (final asset in assets) {
      if (asset.name.toLowerCase() == 'dtv-updater.exe') return asset;
    }
    return null;
  }

  AppUpdateAsset? get currentPlatformAsset =>
      assetForPlatform(Platform.operatingSystem);
}

enum AppUpdateDownloadStatus { downloading, completed, failed }

/// Progress of one update-asset download, shared by the Windows ZIP,
/// Android APK and macOS DMG flows. [totalBytes] is the release asset size;
/// when it is missing (<= 0) the total is unknown and no percentage is
/// fabricated — only the downloaded amount is reported.
class AppUpdateDownloadProgress {
  const AppUpdateDownloadProgress({
    required this.receivedBytes,
    required this.totalBytes,
    this.status = AppUpdateDownloadStatus.downloading,
    this.errorMessage,
  });

  final int receivedBytes;
  final int totalBytes;
  final AppUpdateDownloadStatus status;
  final String? errorMessage;

  bool get hasKnownTotal => totalBytes > 0;

  /// 0..1 when the total is known, otherwise null (indeterminate bar).
  double? get fraction {
    if (status == AppUpdateDownloadStatus.completed) return 1;
    if (!hasKnownTotal) return null;
    return (receivedBytes / totalBytes).clamp(0.0, 1.0);
  }

  int? get percent {
    final value = fraction;
    if (value == null) return null;
    return (value * 100).floor();
  }

  static String formatMegabytes(int bytes) {
    final megabytes = bytes <= 0 ? 0.0 : bytes / (1024 * 1024);
    if (megabytes > 0 && megabytes < 10) {
      return '${megabytes.toStringAsFixed(1)} MB';
    }
    return '${megabytes.round()} MB';
  }

  /// e.g. `45%・90 MB / 200 MB`, or `已下載 68 MB` when the total is unknown.
  String get label {
    final received = formatMegabytes(receivedBytes);
    if (!hasKnownTotal) return '已下載 $received';
    return '$percent%・$received / ${formatMegabytes(totalBytes)}';
  }

  AppUpdateDownloadProgress copyWith({
    int? receivedBytes,
    int? totalBytes,
    AppUpdateDownloadStatus? status,
    String? errorMessage,
  }) {
    return AppUpdateDownloadProgress(
      receivedBytes: receivedBytes ?? this.receivedBytes,
      totalBytes: totalBytes ?? this.totalBytes,
      status: status ?? this.status,
      errorMessage: errorMessage ?? this.errorMessage,
    );
  }
}

/// Limits progress callbacks so a fast download does not rebuild the
/// progress dialog on every network chunk: at most one update per
/// [minInterval], sooner when the displayed percentage changes, and always
/// for the first / terminal (completed or failed) update.
class AppUpdateProgressThrottle {
  AppUpdateProgressThrottle({
    this.minInterval = const Duration(milliseconds: 200),
    this.percentInterval = const Duration(milliseconds: 50),
  });

  final Duration minInterval;
  final Duration percentInterval;

  DateTime? _lastEmittedAt;
  int? _lastReceivedBytes;
  int? _lastPercent;

  bool shouldEmit(
    AppUpdateDownloadProgress progress, {
    DateTime? now,
    bool force = false,
  }) {
    final at = now ?? DateTime.now();
    final percent = progress.percent;
    final emit = force ||
        _lastEmittedAt == null ||
        progress.status != AppUpdateDownloadStatus.downloading ||
        (progress.receivedBytes != _lastReceivedBytes &&
            (at.difference(_lastEmittedAt!) >= minInterval ||
                (percent != null &&
                    percent != _lastPercent &&
                    at.difference(_lastEmittedAt!) >= percentInterval)));
    if (emit) {
      _lastEmittedAt = at;
      _lastReceivedBytes = progress.receivedBytes;
      _lastPercent = percent;
    }
    return emit;
  }
}

class _RetryableUpdateException implements Exception {
  const _RetryableUpdateException(this.message);
  final String message;

  @override
  String toString() => message;
}

class AppUpdateService {
  const AppUpdateService();

  /// Only retries HttpExceptions that indicate a response body ended early.
  /// Ordinary HTTP status failures remain terminal and are not retried.
  static bool isRetryableResponseBodyError(Object error) {
    if (error is! HttpException) return false;
    final message = error.message.toLowerCase();
    return message.contains('connection closed') ||
        message.contains('premature') ||
        message.contains('unexpected eof') ||
        message.contains('unexpected end of') ||
        message.contains('end of file');
  }

  static const latestReleaseApi =
      'https://api.github.com/repos/DickyR15/D-TV/releases/latest';

  // Windows can retrieve a missing trusted root through its native TLS
  // stack. Never accept an invalid certificate or disable verification.
  static bool shouldUseWindowsTLSFallback(Object error, {required bool windows}) =>
      windows &&
      error is HandshakeException &&
      error.toString().contains('CERTIFICATE_VERIFY_FAILED');

  static List<String> windowsTLSArguments(Uri uri, {String? outputPath}) {
    if (uri.scheme != 'https' ||
        uri.userInfo.isNotEmpty ||
        (uri.host != 'api.github.com' && uri.host != 'github.com')) {
      throw const FormatException('GitHub 更新網址無效');
    }
    return [
      '--disable', // Ignore per-user curl configuration, including insecure flags.
      '--fail', '--silent', '--show-error', '--location',
      '--proto', '=https', '--proto-redir', '=https', '--max-redirs', '5',
      '--connect-timeout', '15', '--max-time', outputPath == null ? '25' : '600',
      '--header', outputPath == null
          ? 'Accept: application/vnd.github+json'
          : 'Accept: application/octet-stream',
      '--user-agent', 'D-TV-Updater',
      if (outputPath == null) ...['--max-filesize', '4194304'],
      if (outputPath != null) ...['--output', outputPath],
      '--', uri.toString(),
    ];
  }

  Future<String> _windowsTLSRequest(Uri uri, {String? outputPath}) async {
    final systemRoot = Platform.environment['SystemRoot'];
    if (systemRoot == null || systemRoot.isEmpty) {
      throw StateError('找不到 Windows 系統目錄，請確認系統根憑證');
    }
    final executable = path.join(systemRoot, 'System32', 'curl.exe');
    if (!await File(executable).exists()) {
      throw StateError('找不到 Windows 系統 curl.exe，請更新系統根憑證');
    }
    final result = await Process.run(
      executable,
      windowsTLSArguments(uri, outputPath: outputPath),
      runInShell: false,
      stdoutEncoding: utf8,
    );
    if (result.exitCode != 0) {
      throw StateError('Windows 系統 TLS 更新請求失敗（curl ${result.exitCode}），請確認網路及根憑證');
    }
    final content = result.stdout as String;
    if (outputPath == null && content.length > 4194304) {
      throw const FormatException('GitHub 更新資料超過大小限制');
    }
    return content;
  }

  AppUpdateInfo? _parseUpdateResponse(String content, String installedVersion) {
    final decoded = jsonDecode(content);
    if (decoded is! Map) {
      throw const FormatException('GitHub 更新資訊格式無效');
    }
    return parseRelease(
      Map<String, dynamic>.from(decoded),
      currentVersion: installedVersion,
    );
  }

  Future<AppUpdateInfo?> checkForUpdate({String? currentVersion}) async {
    final installedVersion =
        currentVersion ?? (await PackageInfo.fromPlatform()).version;
    final client = HttpClient()
      ..connectionTimeout = const Duration(seconds: 6)
      ..userAgent = 'D-TV/' + installedVersion;

    try {
      final request = await client
          .getUrl(Uri.parse(latestReleaseApi))
          .timeout(const Duration(seconds: 8));
      request.headers.set(
        HttpHeaders.acceptHeader,
        'application/vnd.github+json',
      );
      final response = await request.close().timeout(
        const Duration(seconds: 8),
      );
      if (response.statusCode != HttpStatus.ok) {
        await response.drain<void>();
        throw HttpException(
          'GitHub 更新服務回應 ' + response.statusCode.toString(),
          uri: Uri.parse(latestReleaseApi),
        );
      }
      final content = await response
          .transform(utf8.decoder)
          .join()
          .timeout(const Duration(seconds: 12));
      return _parseUpdateResponse(content, installedVersion);
    } on HandshakeException catch (error) {
      if (!shouldUseWindowsTLSFallback(error, windows: Platform.isWindows)) rethrow;
      final content = await _windowsTLSRequest(Uri.parse(latestReleaseApi));
      return _parseUpdateResponse(content, installedVersion);
    } finally {
      client.close(force: true);
    }
  }

  Future<File> downloadAsset(
    AppUpdateAsset asset, {
    void Function(AppUpdateDownloadProgress progress)? onProgress,
  }) async {
    final throttle = AppUpdateProgressThrottle();
    void report(int receivedBytes, {bool force = false}) {
      if (onProgress == null) return;
      final progress = AppUpdateDownloadProgress(
        receivedBytes: receivedBytes,
        totalBytes: asset.size,
      );
      if (!throttle.shouldEmit(progress, force: force)) return;
      try {
        onProgress(progress);
      } catch (_) {
        // A broken progress listener must never fail the download itself.
      }
    }

    void reportCompleted(int downloadedBytes) {
      if (onProgress == null) return;
      try {
        onProgress(
          AppUpdateDownloadProgress(
            receivedBytes: downloadedBytes,
            totalBytes: asset.size,
            status: AppUpdateDownloadStatus.completed,
          ),
        );
      } catch (_) {}
    }

    final uri = Uri.tryParse(asset.downloadUrl);
    if (uri == null ||
        uri.scheme != 'https' ||
        uri.host != 'github.com' ||
        !uri.path.contains('/releases/download/')) {
      throw const FormatException('更新檔下載網址無效');
    }
    final safeName = asset.name.replaceAll(RegExp(r'[^A-Za-z0-9._-]'), '_');
    if (safeName.isEmpty || safeName == '.' || safeName == '..') {
      throw const FormatException('更新檔名稱無效');
    }

    Directory baseDirectory;
    if (Platform.isAndroid) {
      baseDirectory = await getTemporaryDirectory();
    } else {
      try {
        baseDirectory =
            await getDownloadsDirectory() ?? await getTemporaryDirectory();
      } catch (_) {
        baseDirectory = await getTemporaryDirectory();
      }
    }
    final directory = Directory(path.join(baseDirectory.path, 'D TV Updates'));
    await directory.create(recursive: true);
    final partial = File(path.join(directory.path, '${safeName}.part'));
    final finalTarget = File(path.join(directory.path, safeName));
    if (await finalTarget.exists()) await finalTarget.delete();
    if (await partial.exists()) await partial.delete();

    Object? lastError;
    report(0, force: true);
    for (var attempt = 1; attempt <= 3; attempt++) {
      if (attempt > 1) report(0, force: true);
      final client = HttpClient()
        ..connectionTimeout = const Duration(seconds: 20)
        ..idleTimeout = const Duration(seconds: 45)
        ..userAgent = 'D-TV-Updater';
      IOSink? sink;
      var readingResponseBody = false;
      try {
        final request = await client.getUrl(uri).timeout(
          const Duration(seconds: 30),
        );
        request.headers.set(
          HttpHeaders.acceptHeader,
          'application/octet-stream',
        );
        final response = await request.close().timeout(
          const Duration(seconds: 45),
        );
        if (response.statusCode != HttpStatus.ok) {
          await response.drain<void>();
          final message =
              '更新檔下載失敗，伺服器回應 ${response.statusCode}';
          if (response.statusCode == 408 ||
              response.statusCode == 429 ||
              response.statusCode >= 500) {
            throw _RetryableUpdateException(message);
          }
          throw HttpException(message, uri: uri);
        }

        sink = partial.openWrite();
        var receivedBytes = 0;
        readingResponseBody = true;
        await for (final chunk in response.timeout(
          const Duration(seconds: 45),
        )) {
          sink.add(chunk);
          receivedBytes += chunk.length;
          report(receivedBytes);
        }
        readingResponseBody = false;
        await sink.flush();
        await sink.close();
        sink = null;
        report(receivedBytes, force: true);

        final file = await _finishDownload(partial, finalTarget, asset, receivedBytes: receivedBytes);
        reportCompleted(await file.length());
        return file;
      } catch (error) {
        lastError = error;
        try {
          await sink?.close();
        } catch (_) {}
        if (await partial.exists()) {
          try {
            await partial.delete();
          } catch (_) {}
        }
        if (shouldUseWindowsTLSFallback(error, windows: Platform.isWindows)) {
          // curl writes the file itself, so poll its length for progress.
          var polling = false;
          final pollTimer = Timer.periodic(
            const Duration(milliseconds: 400),
            (_) async {
              if (polling) return;
              polling = true;
              try {
                if (await partial.exists()) report(await partial.length());
              } catch (_) {
              } finally {
                polling = false;
              }
            },
          );
          try {
            await _windowsTLSRequest(uri, outputPath: partial.path);
            final file = await _finishDownload(partial, finalTarget, asset);
            reportCompleted(await file.length());
            return file;
          } catch (_) {
            if (await partial.exists()) {
              try {
                await partial.delete();
              } catch (_) {}
            }
            rethrow;
          } finally {
            pollTimer.cancel();
          }
        }
        final retryable = error is SocketException ||
            error is TimeoutException ||
            error is _RetryableUpdateException ||
            error is FormatException ||
            (readingResponseBody && isRetryableResponseBodyError(error));
        if (!retryable || attempt == 3) {
          throw StateError(
            '下載更新檔失敗（已嘗試 ${attempt}/3 次）：${error.toString()}',
          );
        }
        await Future<void>.delayed(Duration(seconds: attempt));
      } finally {
        client.close(force: true);
      }
    }
    throw StateError('下載更新檔失敗：${lastError ?? '未知錯誤'}');
  }

  Future<File> _finishDownload(
    File partial,
    File finalTarget,
    AppUpdateAsset asset, {
    int? receivedBytes,
  }) async {
    final downloadedBytes = await partial.length();
    if (downloadedBytes <= 0 ||
        (receivedBytes != null && downloadedBytes != receivedBytes) ||
        (asset.size > 0 && downloadedBytes != asset.size)) {
      throw const FormatException('更新檔下載不完整，請重新檢查更新');
    }
    final expectedDigest = asset.sha256;
    if (expectedDigest != null) {
      final actualDigest = await sha256.bind(partial.openRead()).first;
      if (actualDigest.toString().toLowerCase() != expectedDigest) {
        throw const FormatException(
          '更新檔 SHA-256 校驗失敗，為保護程式完整性，已取消更新',
        );
      }
    }
    return partial.rename(finalTarget.path);
  }

  Future<void> launchWindowsUpdater(
    File archive, {
    required String expectedArchiveSha256,
    required String expectedVersion,
    required String releaseUrl,
  }) async {
    if (!Platform.isWindows) {
      throw UnsupportedError('Windows 更新只支援 Windows');
    }
    if (!await archive.exists() ||
        !archive.path.toLowerCase().endsWith('.zip') ||
        await archive.length() <= 0) {
      throw const FormatException('Windows 更新 ZIP 檔案無效或為空');
    }

    final releaseUri = Uri.tryParse(releaseUrl);
    if (releaseUri == null ||
        releaseUri.scheme != 'https' ||
        releaseUri.host != 'github.com' ||
        !releaseUri.path.startsWith('/DickyR15/D-TV/releases/tag/')) {
      throw const FormatException('Windows 更新頁網址無效');
    }

    final targetVersion = expectedVersion.trim().replaceFirst(
      RegExp(r'^[vV]'),
      '',
    );
    if (!RegExp(r'^\d+\.\d+\.\d+$').hasMatch(targetVersion)) {
      throw const FormatException('Windows 更新版本號格式無效');
    }

    final executable = File(Platform.resolvedExecutable);
    if (!await executable.exists()) {
      throw const FileSystemException('找不到目前執行中的 DTV.exe');
    }
    final installDirectory = executable.parent.path;
    final executableName = path.basename(executable.path);
    if (executableName.toLowerCase() != 'dtv.exe') {
      throw const FormatException('目前執行檔不是受支援的 DTV.exe');
    }

    // Verify against the trusted Release digest before copying or extracting
    // any executable. Never bootstrap from an unverified archive.
    final digest = await verifyWindowsArchive(archive, expectedArchiveSha256);
    final bundledUpdater = File(
      path.join(installDirectory, 'DTV-Updater.exe'),
    );

    final localAppData = Platform.environment['LOCALAPPDATA'];
    if (localAppData == null || localAppData.trim().isEmpty) {
      throw const FileSystemException('無法取得 Windows 使用者的 LOCALAPPDATA 路徑');
    }
    final updaterDirectory = Directory(
      path.join(localAppData, 'D TV', 'Updater'),
    );
    await updaterDirectory.create(recursive: true);
    final updaterTarget = File(
      path.join(updaterDirectory.path, 'DTV-Updater.exe'),
    );
    final updaterStaged = File(
      path.join(updaterDirectory.path, 'DTV-Updater.exe.new'),
    );

    if (await updaterStaged.exists()) await updaterStaged.delete();
    try {
      if (await bundledUpdater.exists() && await bundledUpdater.length() >= 1024) {
        await bundledUpdater.copy(updaterStaged.path);
      } else {
        await extractWindowsUpdater(
          archive,
          updaterStaged,
          expectedArchiveSha256: digest,
        );
      }
      if (await updaterTarget.exists()) await updaterTarget.delete();
      await updaterStaged.rename(updaterTarget.path);
    } finally {
      if (await updaterStaged.exists()) await updaterStaged.delete();
    }

    final arguments = [
      '--process-id=' + pid.toString(),
      '--archive-path=' + archive.absolute.path,
      '--install-directory=' + executable.parent.absolute.path,
      '--executable-name=' + executableName,
      '--expected-version=' + targetVersion,
      '--archive-sha256=' + digest,
      '--release-url=' + releaseUri.toString(),
    ];

    // The helper is cached outside the install directory so it can replace
    // the bundled DTV-Updater.exe without attempting to overwrite itself.
    await Process.start(
      updaterTarget.path,
      arguments,
      mode: ProcessStartMode.detached,
    );

  }

  static Future<String> verifyWindowsArchive(
    File archive,
    String expectedSha256,
  ) async {
    final expected = expectedSha256.toLowerCase();
    if (!RegExp(r'^[0-9a-f]{64}$').hasMatch(expected)) {
      throw const FormatException('Windows 更新 ZIP 缺少有效 SHA-256');
    }
    final actual = (await sha256.bind(archive.openRead()).first).toString();
    if (actual != expected) {
      throw const FormatException('Windows 更新 ZIP SHA-256 校驗失敗');
    }
    return actual;
  }

  /// Extract only the root updater to a caller-controlled staging path.
  /// The verified ZIP remains intact for installation and rollback.
  static Future<void> extractWindowsUpdater(
    File archive,
    File destination, {
    required String expectedArchiveSha256,
  }) async {
    await verifyWindowsArchive(archive, expectedArchiveSha256);
    if (await destination.exists()) {
      throw const FileSystemException('更新器暫存檔已存在');
    }
    final input = InputFileStream(archive.path);
    try {
      final decoder = ZipDecoder();
      final entries = decoder.decodeStream(input);
      final headers = decoder.directory.fileHeaders.where(
        (header) => header.filename.toLowerCase() == 'dtv-updater.exe',
      );
      final matches = entries.where(
        (entry) => entry.name.toLowerCase() == 'dtv-updater.exe',
      ).toList();
      if (headers.length != 1 || matches.length != 1) {
        throw const FormatException('Windows ZIP 必須包含唯一的根目錄 DTV-Updater.exe');
      }
      final entry = matches.single;
      if (entry.name != 'DTV-Updater.exe' ||
          !entry.isFile ||
          entry.isSymbolicLink ||
          entry.size < 1024 ||
          entry.size > 256 * 1024 * 1024) {
        throw const FormatException('Windows ZIP 更新器格式或大小無效');
      }
      final output = OutputFileStream(destination.path);
      try {
        entry.writeContent(output);
      } finally {
        output.closeSync();
      }
      if (await destination.length() != entry.size) {
        throw const FormatException('Windows ZIP 更新器解壓不完整');
      }
      final file = await destination.open();
      try {
        final magic = await file.read(2);
        if (magic.length != 2 || magic[0] != 0x4d || magic[1] != 0x5a) {
          throw const FormatException('Windows ZIP 更新器不是有效 EXE');
        }
      } finally {
        await file.close();
      }
    } catch (_) {
      if (await destination.exists()) await destination.delete();
      rethrow;
    } finally {
      input.closeSync();
    }
  }

  Future<void> openMacDmg(File image) async {
    if (!Platform.isMacOS) {
      throw UnsupportedError('macOS 更新只支援 macOS');
    }
    if (!await image.exists() || !image.path.toLowerCase().endsWith('.dmg')) {
      throw const FormatException('macOS DMG 檔案無效');
    }
    await Process.start(
      'open',
      [image.path],
      mode: ProcessStartMode.detached,
    );
  }

  static AppUpdateInfo? parseRelease(
    Map<String, dynamic> release, {
    required String currentVersion,
  }) {
    if (release['draft'] == true || release['prerelease'] == true) return null;
    final tag = release['tag_name'];
    final title = release['name'];
    final url = Uri.tryParse(release['html_url'] as String? ?? '');
    if (tag is! String ||
        tag.trim().isEmpty ||
        url == null ||
        url.scheme != 'https' ||
        url.host != 'github.com' ||
        !url.path.contains('/releases/tag/')) {
      return null;
    }
    if (!isNewerVersion(currentVersion, tag)) return null;

    final assets = <AppUpdateAsset>[];
    final rawAssets = release['assets'];
    if (rawAssets is List) {
      for (final rawAsset in rawAssets) {
        if (rawAsset is! Map) continue;
        final name = rawAsset['name'];
        final downloadUrl = rawAsset['browser_download_url'];
        final assetUri = Uri.tryParse(
          downloadUrl is String ? downloadUrl : '',
        );
        if (name is! String ||
            name.trim().isEmpty ||
            name.contains('/') ||
            assetUri == null ||
            assetUri.scheme != 'https' ||
            assetUri.host != 'github.com' ||
            !assetUri.path.contains('/releases/download/')) {
          continue;
        }
        final sizeValue = rawAsset['size'];
        assets.add(
          AppUpdateAsset(
            name: name.trim(),
            downloadUrl: assetUri.toString(),
            size: sizeValue is int && sizeValue > 0 ? sizeValue : 0,
            sha256: _parseSha256(rawAsset['digest']),
          ),
        );
      }
    }

    final published =
        DateTime.tryParse(release['published_at'] as String? ?? '');
    return AppUpdateInfo(
      version: tag.trim(),
      title: title is String && title.trim().isNotEmpty ? title.trim() : tag.trim(),
      releaseUrl: url.toString(),
      notes: release['body'] is String ? release['body'] as String : '',
      publishedAt: published,
      assets: List.unmodifiable(assets),
    );
  }

  static String? _parseSha256(Object? value) {
    if (value is! String) return null;
    final text = value.trim();
    if (!text.toLowerCase().startsWith('sha256:')) return null;
    final digest = text.substring(7);
    if (digest.length != 64) return null;
    final isHex = digest.codeUnits.every(
      (unit) =>
          (unit >= 48 && unit <= 57) ||
          (unit >= 65 && unit <= 70) ||
          (unit >= 97 && unit <= 102),
    );
    return isHex ? digest.toLowerCase() : null;
  }

  static bool shouldNotify(
    AppUpdateInfo? update, {
    String? ignoredVersion,
  }) {
    if (update == null) return false;
    final ignored = ignoredVersion?.trim() ?? '';
    return ignored.isEmpty || update.version.trim() != ignored;
  }

  static bool isNewerVersion(String installed, String available) {
    final current = _versionParts(installed);
    final latest = _versionParts(available);
    if (current == null || latest == null) return false;
    for (var i = 0; i < 3; i++) {
      if (latest[i] != current[i]) return latest[i] > current[i];
    }
    return false;
  }

  static List<int>? _versionParts(String value) {
    final match = RegExp(r'(\d+)\.(\d+)(?:\.(\d+))?').firstMatch(value);
    if (match == null) return null;
    return [
      int.parse(match.group(1)!),
      int.parse(match.group(2)!),
      int.parse(match.group(3) ?? '0'),
    ];
  }
}
