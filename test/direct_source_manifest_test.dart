import 'dart:convert';
import 'dart:typed_data';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/direct_source_manifest.dart';

Uint8List bytes(String source) => Uint8List.fromList(utf8.encode(source));
String manifest(String url) => 'module.exports = '+jsonEncode({
  'format':'dtv-direct-v1','id':'demo','version':'1.0.0',
  'items':[{'title':'測試影片','url':url}],
})+';';

void main() {
  test('accepts a declarative direct media manifest', () {
    final parsed = DirectSourceManifest.parse(bytes(manifest('https://example.org/film.mp4')));
    expect(parsed.id, 'demo');
    expect(parsed.entries.single.url.host, 'example.org');
  });
  test('rejects executable code and credential-bearing or unsupported URLs', () {
    for (final text in [
      'module.exports = {home:()=>fetch("https://example.org")};',
      manifest('https://example.org/film.mp4?token=secret'),
      manifest('https://user@example.org/film.mp4'),
      manifest('https://127.0.0.1/film.mp4'),
      manifest('https://example.local/film.mp4'),
      manifest('http://example.org/film.mp4'),
      manifest('https://example.org/api'),
    ]) {
      expect(() => DirectSourceManifest.parse(bytes(text)), throwsFormatException);
    }
  });
}
