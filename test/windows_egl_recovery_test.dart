import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/windows_egl_recovery.dart';

void main() {
  final origin = DateTime.utc(2026);
  test('partial dimensions do not establish visible video', () {
    expect(windowsHasCompleteVideoDimensions(null, null), isFalse);
    expect(windowsHasCompleteVideoDimensions(1920, 0), isFalse);
    expect(windowsHasCompleteVideoDimensions(null, 1080), isFalse);
    expect(windowsHasCompleteVideoDimensions(-1, 1080), isFalse);
    expect(windowsHasCompleteVideoDimensions(1920, 1080), isTrue);
  });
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
  test('preferSoftware recovers after three software successes (half-open)', () {
    final hints = WindowsStartupSurfaceFailures();
    hints.recordFailure();
    hints.recordFailure();
    expect(hints.preferSoftware, isTrue);
    hints.recordSoftwareSuccess();
    hints.recordSoftwareSuccess();
    expect(hints.preferSoftware, isTrue);
    expect(hints.halfOpenTrial, isFalse);
    hints.recordSoftwareSuccess();
    expect(hints.softwareSuccesses, 3);
    expect(hints.preferSoftware, isFalse);
    expect(hints.halfOpenTrial, isTrue);
    hints.recordHardwareSuccess();
    expect(hints.count, 0);
    expect(hints.softwareSuccesses, 0);
    expect(hints.halfOpenTrial, isFalse);
  });
  test('failed hardware trial re-arms software and restarts success count', () {
    final hints = WindowsStartupSurfaceFailures();
    hints.recordFailure();
    hints.recordFailure();
    for (var i = 0; i < 3; i++) {
      hints.recordSoftwareSuccess();
    }
    expect(hints.halfOpenTrial, isTrue);
    hints.recordFailure();
    expect(hints.preferSoftware, isTrue);
    expect(hints.softwareSuccesses, 0);
    expect(hints.halfOpenTrial, isFalse);
  });
  test('single definitive failure can also earn a hardware trial', () {
    final hints = WindowsStartupSurfaceFailures();
    hints.recordFailure();
    expect(hints.preferSoftware, isFalse);
    for (var i = 0; i < 3; i++) {
      hints.recordSoftwareSuccess();
    }
    expect(hints.halfOpenTrial, isTrue);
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
  test('timer suspension does not count toward continuous EGL failure', () {
    final policy = WindowsEglRecovery();
    bool tick(int second, int position) => policy.observe(
          eligible: true,
          hasVideoDimensions: false,
          position: Duration(seconds: position),
          now: origin.add(Duration(seconds: second)),
        );
    expect(tick(0, 0), isFalse);
    expect(tick(1, 1), isFalse);
    expect(tick(20, 2), isFalse);
    for (var i = 21; i < 25; i++) {
      expect(tick(i, i - 18), isFalse);
    }
    expect(tick(25, 7), isTrue);
  });

  test('clock rollback starts a new observation window', () {
    final policy = WindowsEglRecovery();
    bool tick(int second, int position) => policy.observe(
          eligible: true,
          hasVideoDimensions: false,
          position: Duration(seconds: position),
          now: origin.add(Duration(seconds: second)),
        );
    for (var i = 10; i < 15; i++) {
      expect(tick(i, i - 10), isFalse);
    }
    expect(tick(5, 5), isFalse);
    for (var i = 6; i < 10; i++) {
      expect(tick(i, i), isFalse);
    }
    expect(tick(10, 10), isTrue);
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
