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
  if (result is! Map || result['parse'] != 0 ||
      (result['error'] != null && result['error'] != '') ||
      (result['episodeId'] != null && result['episodeId'] != videoId)) {
    throw const FormatException('紅果 JS 未取得相符的影片播放資料');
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
