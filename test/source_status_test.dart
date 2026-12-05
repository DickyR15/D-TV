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
    expect(status.playbackUnavailableMessage, contains('審查端點並非播放端點'));
    expect(status.reviewHttpStatus, 404);
    expect(HongguoUpdateStatus.fromJson({}).playbackInactive, false);
    expect(HongguoUpdateStatus.fromJson({'active': true}).playbackInactive, false);
  });

  test('review failures distinguish HTTP status and suppress unknown raw text', () {
    HongguoUpdateStatus status(String reason) => HongguoUpdateStatus.fromJson({
      'probe': 'verified',
      'review': 'unavailable_or_rejected',
      'reason': reason,
      'active': false,
    });
    expect(status('http_rejected http_status=410').endpointMissing, isTrue);
    expect(status('http_rejected http_status=444').endpointMissing, isFalse);
    expect(status('http_rejected http_status=444').reviewReasonLabel,
        contains('審查請求遭拒（HTTP 444）'));
    expect(status('network_failed').reviewReasonLabel, contains('連線失敗'));
    expect(status('source_verification_failed').reviewReasonLabel, contains('驗證未通過'));
    expect(status('timeout').reviewReasonLabel, contains('逾時'));
    expect(status('unexpected http_status=404 private-data').endpointMissing, isFalse);
    expect(status('unexpected http_status=404 private-data').reviewReasonLabel,
        isNot(contains('private-data')));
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

  test('review-only startup never implies playback activation', () {
    final status = HongguoUpdateStatus.fromJson({
      'playbackMode': 'review_only',
      'active': false,
      'probe': 'checking',
      'review': 'checking',
    });
    expect(status.playbackUnavailableMessage, contains('僅執行 JS 來源審查'));
    expect(status.playbackUnavailableMessage, isNot(contains('仍在檢查中')));
    expect(status.activationLabel, contains('僅供來源審查'));
    final verified = HongguoUpdateStatus.fromJson({
      'playbackMode': 'review_only',
      'active': false,
      'probe': 'verified',
      'review': 'review_verified',
    });
    expect(verified.playbackUnavailableMessage, contains('審查通過均不會啟用播放'));
    expect(verified.playbackInactive, isTrue);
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
