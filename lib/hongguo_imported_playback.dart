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
  if (result['parse'] != 0) {
    throw const FormatException('紅果 JS 未取得直接播放資料');
  }
  final expiresAt = intValue(result['expiresAt']);
  if (expiresAt > 0 && expiresAt <= DateTime.now().millisecondsSinceEpoch) {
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
