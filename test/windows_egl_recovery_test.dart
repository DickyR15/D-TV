import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/windows_egl_recovery.dart';

void main() {
  final origin = DateTime.utc(2026);
  test('two independent startup surface failures suggest software only in this run', () {
    final hints = WindowsStartupSurfaceFailures();
    expect(hints.preferSoftware, isFalse);
    hints.recordFailure();
    expect(hints.preferSoftware, isFalse);
    hints.recordFailure();
    expect(hints.preferSoftware, isTrue);
    hints.recordFailure();
    expect(hints.count, 2);
    hints.reset();
    expect(hints.count, 0);
    expect(hints.preferSoftware, isFalse);
  });
  test('one recovery after five seconds of advancing playback without video', () {
    final policy = WindowsEglRecovery();
    bool tick(int second, {bool eligible = true, bool video = false, int? position}) =>
        policy.observe(eligible: eligible, hasVideoDimensions: video,
          position: Duration(seconds: position ?? second),
          now: origin.add(Duration(seconds: second)));
    for (var i = 0; i < 5; i++) { expect(tick(i), isFalse); }
    expect(tick(5), isTrue);
    expect(tick(6), isFalse);
    policy.reset();
    expect(tick(7), isFalse);
  });
  test('missing media, buffering, video dimensions and stationary position do not trigger', () {
    final policy = WindowsEglRecovery();
    for (var i = 0; i < 20; i++) {
      expect(policy.observe(eligible: false, hasVideoDimensions: false,
          position: Duration(seconds: i), now: origin.add(Duration(seconds: i))), isFalse);
      expect(policy.observe(eligible: true, hasVideoDimensions: true,
          position: Duration(seconds: i), now: origin.add(Duration(seconds: i))), isFalse);
      expect(policy.observe(eligible: true, hasVideoDimensions: false,
          position: Duration.zero, now: origin.add(Duration(seconds: i))), isFalse);
    }
  });
  test('seeking resets the continuous observation window', () {
    final policy = WindowsEglRecovery();
    for (var i = 0; i < 5; i++) {
      expect(policy.observe(eligible: true, hasVideoDimensions: false,
          position: Duration(seconds: i), now: origin.add(Duration(seconds: i))), isFalse);
    }
    expect(policy.observe(eligible: true, hasVideoDimensions: false,
        position: const Duration(minutes: 1), now: origin.add(const Duration(seconds: 5))), isFalse);
  });
}
