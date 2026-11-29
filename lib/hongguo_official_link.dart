import 'models.dart';

/// A user-initiated official detail-page handoff, not an in-app media URL.
/// Never guess the website's opaque episode identifier or export credentials.
Uri? hongguoOfficialDetailUri(Drama drama) {
  if (drama.source != 'hongguo') return null;
  final match = RegExp(r'^hongguo:([1-9][0-9]{0,24})$').firstMatch(drama.id);
  final sourceId = drama.sourceId;
  final id = match?.group(1);
  if (id == null || (sourceId.isNotEmpty && sourceId != id)) return null;
  return Uri.https('hongguoduanju.com', '/detail', {'series_id': id});
}
