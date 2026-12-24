import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:hgtv/app_layout.dart';
import 'package:hgtv/core_bridge.dart';
import 'package:hgtv/detail_screen.dart';
import 'package:hgtv/models.dart';

import 'fixtures.dart';

/// Seasons answers are consumed in order: a [List<DramaSeason>] is
/// returned, anything else is thrown. The last answer repeats.
class _SeasonQueueRepository extends FixtureRepository {
  _SeasonQueueRepository(this.answers);

  final List<Object> answers;
  int seasonCalls = 0;

  @override
  Future<String> cover(Drama drama, {bool force = false}) async => '';

  @override
  Future<List<DramaSeason>> seasons(Drama drama) async {
    final answer = answers[
      seasonCalls < answers.length ? seasonCalls : answers.length - 1
    ];
    seasonCalls++;
    if (answer is List<DramaSeason>) return answer;
    throw answer;
  }
}

const _first = Drama(
  id: 'hongguo:2001',
  source: 'hongguo',
  title: '限流測試第一季',
  episodes: 2,
);
const _second = Drama(
  id: 'hongguo:2002',
  source: 'hongguo',
  title: '限流測試第二季',
  episodes: 2,
);
const _rows = [
  DramaSeason(drama: _first, number: 1, label: '第1季'),
  DramaSeason(drama: _second, number: 2, label: '第2季'),
];

Future<void> _pumpDetail(
  WidgetTester tester,
  _SeasonQueueRepository repository,
) async {
  SharedPreferences.setMockInitialValues({});
  final store = testStore(await SharedPreferences.getInstance());
  addTearDown(store.dispose);
  await tester.pumpWidget(
    AppLayout(
      television: false,
      formFactor: FormFactor.phone,
      child: MaterialApp(
        home: DetailScreen(drama: _first, repository: repository, store: store),
      ),
    ),
  );
  await tester.pump();
  await tester.pump(const Duration(milliseconds: 100));
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('rate-limit classification covers native cap and HTTP 429', () {
    expect(
      isSeasonLookupRateLimited(
        AppFailure('正在处理的请求较多，请稍后重试'),
      ),
      isTrue,
    );
    expect(
      isSeasonLookupRateLimited(Exception('正在處理的請求較多，請稍後重試')),
      isTrue,
    );
    expect(isSeasonLookupRateLimited(Exception('HTTP 429')), isTrue);
    expect(
      isSeasonLookupRateLimited(Exception('Too Many Requests')),
      isTrue,
    );
    expect(isSeasonLookupRateLimited(Exception('请求过于频繁')), isTrue);
    expect(isSeasonLookupRateLimited(AppFailure('作品資訊無效')), isFalse);
    expect(
      isSeasonLookupRateLimited(AppFailure('紅果片源暫時無法使用，請稍後重試')),
      isFalse,
    );
    expect(seasonLookupRetryDelays.length, 4);
  });

  testWidgets('congestion retries with backoff, no error shown', (
    tester,
  ) async {
    final repository = _SeasonQueueRepository([
      AppFailure('正在处理的请求较多，请稍后重试'),
      AppFailure('正在处理的请求较多，请稍后重试'),
      _rows,
    ]);
    await _pumpDetail(tester, repository);
    expect(repository.seasonCalls, 1);
    expect(find.textContaining('系列季別暫時無法載入'), findsNothing);

    await tester.pump(const Duration(seconds: 2));
    await tester.pump();
    expect(repository.seasonCalls, 2);
    expect(find.textContaining('系列季別暫時無法載入'), findsNothing);
    expect(find.text('系列劇'), findsNothing);

    await tester.pump(const Duration(seconds: 5));
    await tester.pump();
    expect(repository.seasonCalls, 3);
    expect(find.text('系列劇'), findsOneWidget);
    expect(
      find.byKey(const ValueKey('official-season-hongguo:2002')),
      findsOneWidget,
    );
    expect(find.textContaining('系列季別暫時無法載入'), findsNothing);
    expect(tester.takeException(), isNull);
  });

  testWidgets('congestion retries are bounded, then formal error', (
    tester,
  ) async {
    final repository = _SeasonQueueRepository([
      AppFailure('正在处理的请求较多，请稍后重试'),
    ]);
    await _pumpDetail(tester, repository);
    // 1 initial attempt + 4 backoff retries (2+5+10+20s), then stop.
    // No error while a retry is still pending; it appears only after
    // the final attempt fails.
    for (var i = 0; i < seasonLookupRetryDelays.length; i++) {
      await tester.pump(seasonLookupRetryDelays[i]);
      await tester.pump();
      if (i < seasonLookupRetryDelays.length - 1) {
        expect(find.textContaining('系列季別暫時無法載入'), findsNothing);
      }
    }
    expect(repository.seasonCalls, 5);
    expect(find.textContaining('系列季別暫時無法載入'), findsOneWidget);
    expect(find.text('重試'), findsOneWidget);
    // No further automatic attempts after the bound.
    await tester.pump(const Duration(minutes: 2));
    await tester.pump();
    expect(repository.seasonCalls, 5);
    expect(tester.takeException(), isNull);
  });

  testWidgets('non-rate-limit failure is not retried', (tester) async {
    final repository = _SeasonQueueRepository([AppFailure('作品資訊無效')]);
    await _pumpDetail(tester, repository);
    expect(repository.seasonCalls, 1);
    expect(find.textContaining('系列季別暫時無法載入'), findsOneWidget);
    await tester.pump(const Duration(minutes: 1));
    await tester.pump();
    expect(repository.seasonCalls, 1);
    expect(tester.takeException(), isNull);
  });

  testWidgets('loaded seasons survive a congested refresh', (tester) async {
    final repository = _SeasonQueueRepository([
      _rows,
      AppFailure('正在处理的请求较多，请稍后重试'),
    ]);
    await _pumpDetail(tester, repository);
    expect(find.text('系列劇'), findsOneWidget);
    expect(repository.seasonCalls, 1);

    // Manual refresh reloads detail + seasons; the congested season
    // lookup must keep the loaded chips and never flash the error.
    await tester.tap(find.byTooltip('更新劇集資訊'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));
    expect(repository.seasonCalls, 2);
    expect(find.text('系列劇'), findsOneWidget);
    expect(find.textContaining('系列季別暫時無法載入'), findsNothing);

    for (final delay in seasonLookupRetryDelays) {
      await tester.pump(delay);
      await tester.pump();
      expect(find.text('系列劇'), findsOneWidget);
      expect(find.textContaining('系列季別暫時無法載入'), findsNothing);
    }
    // Retries exhausted: chips stay, error row stays hidden.
    expect(repository.seasonCalls, 6);
    expect(find.text('系列劇'), findsOneWidget);
    expect(
      find.byKey(const ValueKey('official-season-hongguo:2002')),
      findsOneWidget,
    );
    expect(tester.takeException(), isNull);
  });
}
