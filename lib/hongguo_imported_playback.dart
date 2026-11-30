import 'dart:convert';

import 'models.dart';

(String, String)? hongguoImportedEpisodeIds(Drama drama, Episode episode) {
  if (drama.source != 'hongguo') return null;
  final series = RegExp(r'^hongguo:([0-9]{10,})$').firstMatch(drama.id)?.group(1);
  final video = RegExp(r'^hongguo-cenc://([0-9]{10,})$')
      .firstMatch(episode.raw['videoUrl']?.toString() ?? '')?.group(1);
  if (series == null || video == null ||
      (drama.sourceId.isNotEmpty && drama.sourceId != series)) return null;
  return (series, video);
}

/// A successful JS result is only a proposal; native separately verifies
/// the exact URL against the official public episode data.
String hongguoImportedPublicResult(String raw, String videoId) {
  final result = jsonDecode(raw);
  if (result is! Map ||
      (result['episodeId'] != null && result['episodeId'] != videoId)) {
    throw const FormatException('紅果 JS 未取得相符的影片播放資料');
  }
  if (result['error'] != null && result['error'] != '') {
    // Only known symbolic codes from the source may reach the UI.
    // Never echo arbitrary script exceptions, URLs, headers or credentials.
    const messages = {
      'MISSING_EPISODE': '未取得分集資料',
      'MISSING_MODEL': '未取得播放模型',
      'EMPTY_RESPONSE': 'API 回傳空白',
      'RESPONSE_NOT_UTF8': 'API 回應編碼不相容',
      'BUSINESS_REJECTED': 'API 拒絕請求',
      'SECURITY_BLOCKED': 'API 安全驗證未通過',
      'HTTP_403': 'HTTP 403 存取遭拒',
      'HTTP_429': 'HTTP 429 請求頻率受限',
      'MEDIA_REJECTED': '影片資料未通過驗證',
      'MEDIA_URL_EXPIRED': '影片網址已到期',
      'MEDIA_TYPE_INVALID': '影片類型不相容',
      'MEDIA_NETWORK': '影片網路檢查失敗',
      'MODEL_FAILED': '播放模型解析失敗',
      'SOURCE_CONFIGURATION_MISSING': '片源所需設定缺失',
      'CANCELLED': '播放請求已取消',
    };
    final code = result['error'];
    final message = code is String ? messages[code] : null;
    if (message == null) {
      throw const FormatException('紅果 JS 回報未知播放錯誤');
    }
    throw FormatException('紅果 JS：$message ($code)');
  }
  if (result['episodeId'] != videoId) {
    throw const FormatException('紅果 JS 未回傳相符的分集識別');
  }
  if (result['parse'] != 0) {
    throw const FormatException('紅果 JS 未取得直接播放資料');
  }
  final expiryValue = result['expiresAt'];
  if (expiryValue != null && (expiryValue is! int || expiryValue < 0)) {
    throw const FormatException('紅果 JS 播放有效期限格式無效');
  }
  final expiresAt = expiryValue is int ? expiryValue : 0;
  if (expiresAt > 0 && expiresAt <= DateTime.now().millisecondsSinceEpoch + 5000) {
    throw const FormatException('紅果 JS 回傳影片網址已到期');
  }
  if (result['decryptionKey'] != null && result['decryptionKey'] != '') {
    throw const FormatException('此影片需要平台授權播放環境');
  }
  final url = result['url'];
  if (url is! String || url.isEmpty || url.length > 8192) {
    throw const FormatException('紅果 JS 未回傳有效影片網址');
  }
  final uri = Uri.tryParse(url);
  if (uri == null || uri.scheme != 'https' || uri.host.isEmpty ||
      uri.userInfo.isNotEmpty || uri.hasFragment) {
    throw const FormatException('紅果 JS 回傳的影片網址無效');
  }
  return url;
}

/// Shared JS-to-native playback contract used by the production repository.
/// A worker result cannot grant access: the native verifier must authorize
/// the episode first, and independently approve the exact proposed URL.
/// This bridge deliberately does not provision third-party API credentials.
Future<PlaybackPlan> resolveHongguoVerifiedPublicPlayback({
  required String seriesId,
  required String videoId,
  required int quality,
  required void Function() ensureCurrent,
  required Future<Map<String, dynamic>> Function() verifyPublicEpisode,
  required Future<Map<String, dynamic>> Function(
    List<dynamic> args, Map<String, String> publicPages,
  ) invoke,
  required Future<PlaybackPlan> Function(String selected) approve,
  required Future<void> Function(String session) release,
  required void Function(String stage) report,
}) async {
  ensureCurrent();
  report('public_episode_verify');
  final Map<String, dynamic> projected;
  try {
    projected = await verifyPublicEpisode();
  } catch (_) {
    ensureCurrent();
    report('public_episode_rejected js_executed=false');
    rethrow;
  }
  ensureCurrent();
  final address = 'https://hongguoduanju.com/player/$seriesId/$videoId';
  final body = projected['body'];
  if (projected['url'] != address || body is! String || body.isEmpty ||
      utf8.encode(body).length > 32 * 1024) {
    throw const FormatException('紅果公開網頁橋接資料無效');
  }
  report('invoke_play transport=public_projection');
  final Map<String, dynamic> result;
  try {
    result = await invoke(
      ['官方直鏈', address, [
        {'seriesId': seriesId},
        if (quality > 0) {'quality': quality},
      ]],
      {address: body},
    );
  } catch (_) {
    ensureCurrent();
    report('invoke_failed');
    throw const FormatException('紅果 JS play() 無法執行：公開網頁橋接不支援所需 App API 介面');
  }
  ensureCurrent();
  final raw = result['json'];
  if (raw is! String || utf8.encode(raw).length > 256 * 1024) {
    throw const FormatException('紅果 JS 未回傳有效播放結果');
  }
  report('result_received');
  final selected = hongguoImportedPublicResult(raw, videoId);
  ensureCurrent();
  report('native_candidate_verify');
  final plan = await approve(selected);
  try {
    ensureCurrent();
    if (plan.url.trim().isEmpty || plan.decryptionKey.isNotEmpty) {
      throw const FormatException('已驗證的公開播放資料無效');
    }
    if (plan.expiresAt > 0 &&
        plan.expiresAt <= DateTime.now().millisecondsSinceEpoch + 5000) {
      throw const FormatException('已驗證的播放網址即將到期');
    }
    report('public_plan_verified quality=${plan.quality}');
    return plan;
  } catch (_) {
    if (plan.session.isNotEmpty) {
      try { await release(plan.session); } catch (_) {}
    }
    rethrow;
  }
}

/// Synthetic IDs are used exclusively for an isolated offline contract check.
/// Never return URLs, headers, keys or arbitrary error text from the module.
const hongguoOfflineProbeSeries = '1000000000000000001';
const hongguoOfflineProbeVideo = '1000000000000000002';

String hongguoOfflinePlayProbeResult(String raw) {
  if (utf8.encode(raw).length > 256 * 1024) {
    throw const FormatException('紅果 JS 離線播放測試結果過大');
  }
  final value = jsonDecode(raw);
  if (value is! Map || value['parse'] != 0 ||
      value['episodeId'] != hongguoOfflineProbeVideo ||
      value['url'] != '' ||
      (value['decryptionKey'] != null && value['decryptionKey'] != '')) {
    throw const FormatException('紅果 JS 離線播放測試結果不符合介面');
  }
  final code = value['error'];
  const known = {
    'MODEL_FAILED', 'MISSING_MODEL', 'MISSING_EPISODE', 'EMPTY_RESPONSE',
    'SOURCE_CONFIGURATION_MISSING', 'MEDIA_REJECTED', 'MEDIA_NETWORK',
    'SECURITY_BLOCKED', 'BUSINESS_REJECTED', 'CANCELLED', 'NO_STREAM',
    'RESPONSE_NOT_UTF8', 'HTTP_403', 'HTTP_429',
  };
  if (code is! String || !known.contains(code)) {
    throw const FormatException('紅果 JS 離線播放測試回傳未知狀態');
  }
  return code;
}
