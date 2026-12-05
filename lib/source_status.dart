import 'models.dart';

DateTime? sourceTime(Object? value) {
  final time = DateTime.tryParse('$value');
  return time != null && time.year >= 2000 ? time.toLocal() : null;
}

class SourceHealthStep {
  SourceHealthStep.fromJson(Map<String, dynamic> json)
    : name = json['name'] as String? ?? '',
      state = json['state'] as String? ?? '',
      message = json['message'] as String? ?? '',
      host = json['host'] as String? ?? '',
      httpStatus = intValue(json['httpStatus']),
      elapsedMs = intValue(json['elapsedMs']),
      cfRay = json['cfRay'] as String? ?? '';

  final String name, state, message, host, cfRay;
  final int httpStatus, elapsedMs;
}

class SourceHealth {
  SourceHealth.fromJson(Map<String, dynamic> json)
    : checkedAt = sourceTime(json['checkedAt']),
      state = json['state'] as String? ?? '',
      sample = json['sample'] as String? ?? '',
      steps = [
        for (final step in json['steps'] as List? ?? [])
          SourceHealthStep.fromJson(Map<String, dynamic>.from(step as Map)),
      ];

  final DateTime? checkedAt;
  final String state, sample;
  final List<SourceHealthStep> steps;
  String get label => switch (state) {
    'ok' => '連線檢測通過',
    'catalogOnly' => '目錄正常 · 播放未檢測',
    'warning' => '目錄有警告 · 播放路徑已驗證',
    'checking' => '檢測中',
    'failed' => '檢測未通過',
    _ => '尚未檢測',
  };
}

class SourceStatus {
  SourceStatus.fromJson(Map<String, dynamic> json)
    : source = json['source'] as String? ?? '',
      count = intValue(json['count']),
      unknownVip = intValue(json['unknownVip']),
      page = intValue(json['page']),
      hasMore = json['hasMore'] == true,
      updatedAt = sourceTime(json['updatedAt']),
      running = json['running'] == true,
      operation = json['operation'] as String? ?? '',
      stage = json['stage'] as String? ?? '',
      completed = intValue(json['completed']),
      total = intValue(json['total']),
      added = intValue(json['added']),
      error = json['error'] as String? ?? '',
      storageError = json['storageError'] as String? ?? '',
      startedAt = sourceTime(json['startedAt']),
      finishedAt = sourceTime(json['finishedAt']),
      retryAt = sourceTime(json['retryAt']),
      health = json['health'] is Map
          ? SourceHealth.fromJson(
              Map<String, dynamic>.from(json['health'] as Map),
            )
          : null;

  final String source, operation, stage, error, storageError;
  final int count, page, completed, total, added, unknownVip;
  final bool hasMore, running;
  final DateTime? updatedAt, startedAt, finishedAt, retryAt;
  final SourceHealth? health;

  String get operationLabel => switch (operation) {
    'update' => '目錄更新',
    'more' => '載入更多目錄',
    'metadata' => '補齊劇集資料',
    'vipMetadata' => '補齊 VIP 資料',
    'check' => '播放健康檢查',
    'checkCatalog' => '目錄連線檢查',
    'retrySave' => '重試儲存',
    _ => '片源任務',
  };

  int get retrySeconds {
    if (retryAt == null) return 0;
    return ((retryAt!.difference(DateTime.now()).inMilliseconds / 1000).ceil())
        .clamp(0, 3600);
  }
}

/// Returns only currently enabled sources for the diagnostic screen.
/// Restricted sources are hidden when no administrator password exists,
/// including stale switch preferences left by older app versions.
List<SourceSite> sourceDiagnosticsSources({
  required Iterable<SourceSite> enabledSources,
  required bool administratorPasswordConfigured,
}) => [
  for (final source in enabledSources)
    if (!SourceSite.isRestricted(source.id) ||
        administratorPasswordConfigured)
      source,
];

/// Read-only startup diagnostics, independent of playback health.
class HongguoUpdateStatus {
  HongguoUpdateStatus.fromJson(Map<String, dynamic> json)
    : configuration = json['configuration'] as String? ?? '',
      probe = json['probe'] as String? ?? '',
      review = json['review'] as String? ?? '',
      removed = intValue(json['legacyRemoved']),
      cleanupFailed = intValue(json['legacyCleanupFailed']),
      playbackInactive = json['active'] == false,
      endpointMissing = (json['reason'] as String? ?? '').contains('http_status=404');

  final String configuration, probe, review;
  final int removed, cleanupFailed;
  final bool playbackInactive, endpointMissing;

  String get playbackUnavailableMessage {
    if (checking) return '紅果模組仍在檢查中，尚未啟用播放模組。';
    if (endpointMissing && probe == 'verified') {
      return '更新服務連線與探針驗證正常，但遠端尚未提供新版播放模組（HTTP 404）。重新啟動無法解決尚未部署的問題。';
    }
    return '紅果尚無已啟用的播放模組，請查看片源診斷。離線審查通過不代表可播放。';
  }

  bool get checking => probe == 'checking' || review == 'checking';
  String get configurationLabel => switch (configuration) {
    'checking' => '已設定啟動檢查',
    'not_configured' => '尚未設定更新服務',
    'invalid_configuration' => '更新服務設定無效',
    _ => '尚未檢查',
  };
  String get probeLabel => switch (probe) {
    'verified' => '探針簽章、SHA-256 與 JS 執行驗證通過',
    'failed' => '探針驗證失敗',
    'checking' => '檢查中',
    _ => '尚未檢查',
  };
  String get reviewLabel => switch (review) {
    'review_verified' => '單檔來源已下載並通過離線檢查',
    'review_cache_verified' => '遠端不可用，本機審查快取驗證通過',
    'unavailable_or_rejected' => '遠端來源未提供或驗證未通過',
    'checking' => '檢查中',
    _ => '尚未檢查',
  };
  String get activationLabel => '未啟用新版播放模組';
  String get cleanupLabel => '已清除 $removed 個舊版檔案，$cleanupFailed 個清除失敗';
}
