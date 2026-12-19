import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/playback_startup_sync.dart';

bool take(
  PlaybackStartupSyncGate gate, {
  bool enabled = true,
  bool androidTvEmbed = true,
  bool normalStart = true,
  bool foreground = true,
  bool playIntent = true,
}) => gate.take(
  enabled: enabled,
  androidTvEmbed: androidTvEmbed,
  normalStart: normalStart,
  foreground: foreground,
  playIntent: playIntent,
);

void main() {
  test('only the first open on a supported fresh controller can wait', () {
    final gate = PlaybackStartupSyncGate();
    expect(take(gate), isTrue);
    expect(take(gate), isFalse);
    expect(take(PlaybackStartupSyncGate(), enabled: false), isFalse);
    expect(take(PlaybackStartupSyncGate(), androidTvEmbed: false), isFalse);
    expect(take(PlaybackStartupSyncGate(), normalStart: false), isFalse);
    expect(take(PlaybackStartupSyncGate(), foreground: false), isFalse);
    final paused = PlaybackStartupSyncGate();
    expect(take(paused, playIntent: false), isFalse);
    // The controller might have rendered a paused frame in the meantime.
    expect(take(paused), isFalse);
  });

  test('unavailable or late frame signal disables the trial for this run', () {
    final session = PlaybackStartupSyncSession();
    session.record(PlaybackStartupSyncResult.cancelled);
    session.record(PlaybackStartupSyncResult.frameSignal);
    expect(session.available, isTrue);
    session.record(PlaybackStartupSyncResult.timedOut);
    expect(session.available, isFalse);
    expect(take(PlaybackStartupSyncGate(), enabled: session.available), isFalse);
    expect(PlaybackStartupSyncSession().available, isTrue);
    for (final result in [
      PlaybackStartupSyncResult.unavailable,
      PlaybackStartupSyncResult.alreadyPlaying,
    ]) {
      final other = PlaybackStartupSyncSession()..record(result);
      expect(other.available, isFalse);
    }
  });

  test('do not advance playback until the frame signal arrives', () async {
    final frame = Completer<void>();
    var resumes = 0;
    final result = finishPlaybackStartup(
      waitForFrame: () => frame.future,
      canResume: () => true,
      isPlaying: () => false,
      resume: () async { resumes++; },
    );
    expect(resumes, 0);
    frame.complete();
    expect(await result, PlaybackStartupSyncResult.frameSignal);
    expect(resumes, 1);
  });

  test('missing signal falls back once without reopening or muting', () async {
    final frame = Completer<void>();
    var resumes = 0;
    expect(await finishPlaybackStartup(
      waitForFrame: () => frame.future,
      canResume: () => true,
      isPlaying: () => false,
      resume: () async { resumes++; },
      budget: Duration.zero,
    ), PlaybackStartupSyncResult.timedOut);
    expect(resumes, 1);
    frame.complete();
    await Future<void>.value();
    expect(resumes, 1);
  });

  test('unsupported notification falls back to ordinary play once', () async {
    var resumes = 0;
    expect(await finishPlaybackStartup(
      waitForFrame: () async { throw StateError('unsupported'); },
      canResume: () => true,
      isPlaying: () => false,
      resume: () async { resumes++; },
    ), PlaybackStartupSyncResult.unavailable);
    expect(resumes, 1);
  });

  test('navigation or lifecycle change cancels the deferred play', () async {
    final frame = Completer<void>();
    var current = true;
    var resumes = 0;
    final result = finishPlaybackStartup(
      waitForFrame: () => frame.future,
      canResume: () => current,
      isPlaying: () => false,
      resume: () async { resumes++; },
    );
    current = false;
    frame.complete();
    expect(await result, PlaybackStartupSyncResult.cancelled);
    expect(resumes, 0);
  });

  test('a backend already playing is never started a second time', () async {
    final frame = Completer<void>();
    var playing = false;
    var resumes = 0;
    final result = finishPlaybackStartup(
      waitForFrame: () => frame.future,
      canResume: () => true,
      isPlaying: () => playing,
      resume: () async { resumes++; },
    );
    playing = true;
    frame.complete();
    expect(await result, PlaybackStartupSyncResult.alreadyPlaying);
    expect(resumes, 0);
  });
}
