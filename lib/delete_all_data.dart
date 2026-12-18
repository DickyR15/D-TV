import 'dart:io';

import 'package:path_provider/path_provider.dart';

import 'core_bridge.dart';
import 'diary_service.dart';
import 'local_store.dart';

/// Deletes every piece of local app data and then exits the process.
///
/// Inventory of what is removed:
/// - SharedPreferences (legacy snapshot keys, cast cache, misc flags).
/// - The whole application-support directory, wiped by the native core:
///   the Flutter LocalStore files (`D TV/store`: profiles, favorites, watch
///   history, search history, source order/switches, settings), imported
///   pure_core presets and guest sessions, provider catalog/ranking/cover
///   caches, Hongguo device registration, resource settings, LAN identity,
///   downloaded-module caches, video-enhancement assets, and the playback
///   debug logs (`logs/app.log`, `playback-diary.log`).
/// - The application cache directory contents, best effort (system shader
///   caches may be locked by the OS and are not user data).
///
/// Exported files outside the app sandbox (setting backups and playback logs
/// the user saved to Downloads/Documents) are user files and are not touched.
/// Bundled presets live in the app package, so the next launch behaves like a
/// fresh install: default sources enabled, bundled JS re-imported.
///
/// Any failure throws and leaves the process running with writers resumed, so
/// the user can retry instead of ending up half-deleted.
Future<void> deleteAllAppDataAndExit({
  required LocalStore store,
  required AppRepository repository,
  Future<Directory> Function() supportDirectory =
      getApplicationSupportDirectory,
  Future<Directory> Function() cacheDirectory = getApplicationCacheDirectory,
  void Function() exitApp = _exitProcess,
}) async {
  await store.quiesceForDataDeletion();
  DiaryService.shutdownForDataDeletion();
  try {
    final cleared = await store.preferences.clear();
    if (!cleared) {
      throw AppFailure('無法清除本機設定資料，請重新開啟程式後再試一次');
    }
    await repository.deleteAllData();
    await _verifySupportDirectoryEmpty(supportDirectory);
    await _clearCacheDirectoryBestEffort(cacheDirectory);
  } catch (_) {
    store.resumeAfterFailedDataDeletion();
    DiaryService.resumeAfterFailedDataDeletion();
    rethrow;
  }
  // No success log line here: writing one would recreate the debug log that
  // was just deleted. Failures surface through the thrown error instead.
  exitApp();
}

Future<void> _verifySupportDirectoryEmpty(
  Future<Directory> Function() supportDirectory,
) async {
  final directory = await supportDirectory();
  if (!await directory.exists()) return;
  // Anything recreated between the native wipe and now (for example a late
  // log write) gets one Dart-side removal pass; leftovers are a formal
  // failure rather than a silent half-delete.
  var leftovers = 0;
  await for (final entry in directory.list(followLinks: false)) {
    try {
      await entry.delete(recursive: true);
    } on FileSystemException {
      leftovers++;
    }
  }
  if (leftovers > 0) {
    throw AppFailure('有 $leftovers 個本機資料項目無法刪除，請關閉其他占用程式後再試一次');
  }
}

Future<void> _clearCacheDirectoryBestEffort(
  Future<Directory> Function() cacheDirectory,
) async {
  try {
    final directory = await cacheDirectory();
    if (!await directory.exists()) return;
    await for (final entry in directory.list(followLinks: false)) {
      try {
        await entry.delete(recursive: true);
      } on FileSystemException {
        // Locked system caches (shaders) are not user data; the OS reclaims
        // them and a fresh launch rebuilds what it needs.
      }
    }
  } catch (_) {
    // Cache cleanup must not block the exit after the real data is gone.
  }
}

void _exitProcess() {
  // Android TV, Windows, macOS, Linux, and iOS all terminate here; the data
  // is already wiped, so there is no state left to save or restore.
  exit(0);
}
