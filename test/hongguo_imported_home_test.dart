import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/hongguo_imported_home.dart';
import 'package:hgtv/models.dart';
import 'package:hgtv/local_snapshot.dart';

void main() {
  const digest = 'd2c739348d5b92830aa3986c2e71346863b3595d671012211a9620a97d72bd08';
  const raw = '{"class":[{"type_id":"real-drama","type_name":"真人剧"},{"type_id":"comic-drama","type_name":"漫剧"},{"type_id":"ai-drama","type_name":"AI剧"}],"filters":{}}';
  test('original home result maps to existing Hongguo native category IDs', () {
    final home = HongguoImportedHome.fromHome(digest,'1.1.0-dev.23',raw);
    final saved = HongguoImportedHome.decode(home.encode());
    expect(saved.digest,digest);
    expect(saved.categories.map((c)=>c.id), ['short_play','comic_series','ai_series']);
    const native = [CatalogCategory.all,CatalogCategory('ai_series','AI 劇'),
      CatalogCategory('comic_series','漫劇'),CatalogCategory('short_play','真人劇')];
    expect(saved.apply(native).map((c)=>c.id), ['', 'short_play','comic_series','ai_series']);
    expect(saved.apply([CatalogCategory.all]), [CatalogCategory.all]);
    expect(LocalSnapshot.owns('hongguoImportedHome'), isTrue);
    expect(LocalSnapshot.owns('profile.admin.hongguoImportedHome'), isTrue);
  });
  test('additional native categories are preserved in their original slots', () {
    final home = HongguoImportedHome.fromHome(digest,'1.1.0-dev.23',raw);
    const native = [CatalogCategory.all, CatalogCategory('ai_series','AI 劇'),
      CatalogCategory('extra','其他'), CatalogCategory('comic_series','漫劇'),
      CatalogCategory('short_play','真人劇')];
    expect(home.apply(native).map((c)=>c.id), ['', 'short_play', 'extra', 'comic_series', 'ai_series']);
    expect(home.apply(native)[2], same(native[2]));
  });
  test('unknown category is never adopted', () {
    expect(()=>HongguoImportedHome.fromHome(digest,'1.1.0-dev.23',
      raw.replaceAll('real-drama','unknown')), throwsFormatException);
  });
}
