import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/widgets.dart';

void main() {
  test(
    'poster scheduler only bypasses background work during playback',
    () async {
      final started = <int>[];
      final gates = <int, Completer<void>>{
        for (var id = 1; id <= 16; id++) id: Completer<void>(),
      };
      final jobs = <int, Future<void>>{};
      var paused = false;

      void enqueue(int id, {bool priority = false}) {
        CoverRequestScheduler.add(() {
          jobs[id] = CoverRequestScheduler.run(() async {
            started.add(id);
            await gates[id]!.future;
            return '$id';
          });
        }, priority: priority);
      }

      try {
        for (var id = 1; id <= 12; id++) {
          enqueue(id);
        }
        expect(started, [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12]);

        CoverRequestScheduler.pauseBackground();
        paused = true;
        enqueue(13);
        enqueue(14, priority: true);
        enqueue(15);
        enqueue(16, priority: true);

        for (var id = 1; id <= 12; id++) {
          gates[id]!.complete();
        }
        await Future<void>.delayed(Duration.zero);
        await Future<void>.delayed(Duration.zero);
        expect(started, [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 14, 16]);

        gates[14]!.complete();
        gates[16]!.complete();
        await Future<void>.delayed(Duration.zero);
        await Future<void>.delayed(Duration.zero);
        expect(started, [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 14, 16]);

        CoverRequestScheduler.resumeBackground();
        paused = false;
        expect(started, [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 14, 16, 13, 15]);
        gates[13]!.complete();
        gates[15]!.complete();
        await Future.wait(jobs.values);
      } finally {
        if (paused) CoverRequestScheduler.resumeBackground();
        for (final gate in gates.values) {
          if (!gate.isCompleted) gate.complete();
        }
        await Future.wait(jobs.values);
      }
    },
  );

  test(
    'poster scheduler completes older visible requests before newer backlog',
    () async {
      final started = <int>[];
      final gates = <int, Completer<void>>{
        for (var id = 1; id <= 15; id++) id: Completer<void>(),
      };
      final jobs = <int, Future<void>>{};

      void enqueue(int id) {
        CoverRequestScheduler.add(() {
          jobs[id] = CoverRequestScheduler.run(() async {
            started.add(id);
            await gates[id]!.future;
            return '$id';
          });
        });
      }

      try {
        // Fill the twelve active slots, then build up a short backlog.
        for (var id = 1; id <= 12; id++) {
          enqueue(id);
        }
        expect(started, [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12]);

        for (var id = 13; id <= 15; id++) {
          enqueue(id);
        }
        expect(started, [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12]);

        for (var id = 1; id <= 12; id++) {
          gates[id]!.complete();
        }
        await Future<void>.delayed(Duration.zero);
        await Future<void>.delayed(Duration.zero);

        expect(started, [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15]);

        for (var id = 13; id <= 15; id++) {
          gates[id]!.complete();
        }
        await Future.wait(jobs.values);
      } finally {
        for (final gate in gates.values) {
          if (!gate.isCompleted) gate.complete();
        }
        await Future.wait(jobs.values);
      }
    },
  );

}
