import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/source_status.dart';
import 'package:hgtv/models.dart';

void main() {
  test('missing remote module is not mistaken for network failure', () {
    final status = HongguoUpdateStatus.fromJson({
      'probe': 'verified',
      'review': 'unavailable_or_rejected',
      'reason': 'http_rejected http_status=404',
      'active': false,
    });
    expect(status.playbackInactive, true);
    expect(status.playbackUnavailableMessage, contains('HTTP 404'));
    expect(status.playbackUnavailableMessage, contains('尚未部署'));
    expect(HongguoUpdateStatus.fromJson({}).playbackInactive, false);
    expect(HongguoUpdateStatus.fromJson({'active': true}).playbackInactive, false);
  });

  test('module diagnostics do not conflate verified review with playback', () {
    final status = HongguoUpdateStatus.fromJson({
      'configuration': 'checking',
      'probe': 'verified',
      'review': 'review_cache_verified',
      'legacyRemoved': 2,
      'legacyCleanupFailed': 1,
      'active': true,
    });
    expect(status.probeLabel, contains('驗證通過'));
    expect(status.reviewLabel, contains('本機審查快取'));
    expect(status.activationLabel, '未啟用新版播放模組');
    expect(status.cleanupLabel, '已清除 2 個舊版檔案，1 個清除失敗');
    expect(status.checking, false);
    expect(HongguoUpdateStatus.fromJson({}).probeLabel, '尚未檢查');
    expect(HongguoUpdateStatus.fromJson({'review': 'checking'}).checking, true);
  });

  test('source health labels use Taiwan Traditional Chinese wording', () {
    expect(SourceHealth.fromJson({'state': 'ok'}).label, '連線檢測通過');
    expect(SourceHealth.fromJson({'state': 'failed'}).label, '檢測未通過');
  });

  test('source task operations have distinct diagnostic labels', () {
    expect(
      SourceStatus.fromJson({'operation': 'update'}).operationLabel,
      '目錄更新',
    );
    expect(
      SourceStatus.fromJson({'operation': 'check'}).operationLabel,
      '播放健康檢查',
    );
    expect(
      SourceStatus.fromJson({'operation': 'metadata'}).operationLabel,
      '補齊劇集資料',
    );
  });

  test('diagnostics hide advanced sources without an administrator password', () {
    final visible = sourceDiagnosticsSources(
      enabledSources: [
        SourceSite.hongguo,
        SourceSite.hanxiaoquan,
        SourceSite.duoduo,
        SourceSite.dsd,
      ],
      administratorPasswordConfigured: false,
    );
    expect(
      visible.map((source) => source.id),
      ['hongguo', 'hanxiaoquan', 'duoduo'],
    );
  });

  test('diagnostics include advanced sources only when password is configured', () {
    final visible = sourceDiagnosticsSources(
      enabledSources: [SourceSite.hongguo, SourceSite.dsd],
      administratorPasswordConfigured: true,
    );
    expect(visible.map((source) => source.id), ['hongguo', 'dsd']);
  });
}
