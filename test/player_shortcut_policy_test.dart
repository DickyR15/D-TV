import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:hgtv/playback_preferences.dart';
import 'package:hgtv/player_interactions.dart';
import 'package:hgtv/player_shortcuts.dart';

void main() {
  group('player shortcut key policy', () {
    test('desktop playback allows shortcuts regardless of button focus', () {
      expect(
        playerShortcutKeyAllowed(
          enabled: true,
          television: false,
          panelOpen: false,
          routeCurrent: true,
          editingText: false,
        ),
        isTrue,
      );
    });

    test('television, open panel, covered route and typing are excluded', () {
      for (final allowed in [
        // Switch off: desktop shortcuts never fire.
        playerShortcutKeyAllowed(
          enabled: false,
          television: false,
          panelOpen: false,
          routeCurrent: true,
          editingText: false,
        ),
        playerShortcutKeyAllowed(
          enabled: true,
          television: true,
          panelOpen: false,
          routeCurrent: true,
          editingText: false,
        ),
        playerShortcutKeyAllowed(
          enabled: true,
          television: false,
          panelOpen: true,
          routeCurrent: true,
          editingText: false,
        ),
        playerShortcutKeyAllowed(
          enabled: true,
          television: false,
          panelOpen: false,
          routeCurrent: false,
          editingText: false,
        ),
        playerShortcutKeyAllowed(
          enabled: true,
          television: false,
          panelOpen: false,
          routeCurrent: true,
          editingText: true,
        ),
      ]) {
        expect(allowed, isFalse);
      }
    });
    test('default bindings preserve the shipped shortcuts', () {
      final defaults = PlayerShortcutBindings.defaults;
      PlayerKeyBinding key(LogicalKeyboardKey value) =>
          PlayerKeyBinding.of(value);
      expect(defaults.slotsFor(PlayerShortcutAction.playPause), [
        key(LogicalKeyboardKey.space),
        key(LogicalKeyboardKey.keyK),
      ]);
      expect(defaults.slotsFor(PlayerShortcutAction.nextEpisode).first,
          key(LogicalKeyboardKey.pageDown));
      expect(defaults.slotsFor(PlayerShortcutAction.previousEpisode).first,
          key(LogicalKeyboardKey.pageUp));
      expect(defaults.slotsFor(PlayerShortcutAction.seekForward).first,
          key(LogicalKeyboardKey.arrowRight));
      expect(defaults.slotsFor(PlayerShortcutAction.seekBackward).first,
          key(LogicalKeyboardKey.arrowLeft));
      expect(defaults.slotsFor(PlayerShortcutAction.seekForward10).first,
          key(LogicalKeyboardKey.keyL));
      expect(defaults.slotsFor(PlayerShortcutAction.seekBackward10).first,
          key(LogicalKeyboardKey.keyJ));
      expect(defaults.slotsFor(PlayerShortcutAction.volumeUp).first,
          key(LogicalKeyboardKey.arrowUp));
      expect(defaults.slotsFor(PlayerShortcutAction.volumeDown).first,
          key(LogicalKeyboardKey.arrowDown));
      expect(defaults.slotsFor(PlayerShortcutAction.mute).first,
          key(LogicalKeyboardKey.keyM));
      expect(defaults.slotsFor(PlayerShortcutAction.fullscreen), [
        key(LogicalKeyboardKey.keyF),
        key(LogicalKeyboardKey.f11),
      ]);
      expect(defaults.isDefault, isTrue);
    });

    test('assign steals a binding from its previous action only', () {
      final space = PlayerKeyBinding.of(LogicalKeyboardKey.space);
      final edited = PlayerShortcutBindings.defaults.assign(
        PlayerShortcutAction.mute,
        0,
        space,
      );
      expect(edited.actionFor(space), PlayerShortcutAction.mute);
      expect(
        edited.slotsFor(PlayerShortcutAction.playPause),
        [null, PlayerKeyBinding.of(LogicalKeyboardKey.keyK)],
      );
      // Restoring one action takes its defaults back from the thief.
      final restored = edited.restoreAction(PlayerShortcutAction.playPause);
      expect(restored.actionFor(space), PlayerShortcutAction.playPause);
      expect(restored.slotsFor(PlayerShortcutAction.mute).first, isNull);
    });

    test('reserved keys cannot be bound', () {
      for (final binding in [
        PlayerKeyBinding.of(LogicalKeyboardKey.escape),
        PlayerKeyBinding.of(LogicalKeyboardKey.goBack),
        PlayerKeyBinding.of(LogicalKeyboardKey.enter),
        PlayerKeyBinding.of(LogicalKeyboardKey.select),
        PlayerKeyBinding.of(LogicalKeyboardKey.tab),
        PlayerKeyBinding.of(LogicalKeyboardKey.f1),
        PlayerKeyBinding.of(LogicalKeyboardKey.mediaPlayPause),
        PlayerKeyBinding.of(LogicalKeyboardKey.digit1, control: true),
        PlayerKeyBinding.of(LogicalKeyboardKey.keyF, control: true),
        PlayerKeyBinding.of(LogicalKeyboardKey.controlLeft),
      ]) {
        expect(
          playerShortcutReservedReason(binding),
          isNotNull,
          reason: binding.label,
        );
      }
      // The same key with different modifiers is a different binding.
      expect(
        playerShortcutReservedReason(
          PlayerKeyBinding.of(LogicalKeyboardKey.keyF, shift: true),
        ),
        isNull,
      );
      expect(
        PlayerKeyBinding.of(LogicalKeyboardKey.keyP, control: true).label,
        'Ctrl + P',
      );
    });

    test('custom bindings round-trip and corrupt data degrades safely', () {
      final custom = PlayerShortcutBindings.defaults
          .assign(
            PlayerShortcutAction.mute,
            1,
            PlayerKeyBinding.of(LogicalKeyboardKey.keyP, control: true),
          )
          .assign(PlayerShortcutAction.fullscreen, 0, null);
      final preferences = const PlaybackPreferences().copyWith(
        shortcutBindings: custom,
      );
      expect(
        PlaybackPreferences.fromJson(preferences.toJson())
            .effectiveShortcutBindings,
        custom,
      );
      // Older saved preferences without bindings keep the defaults.
      expect(
        PlaybackPreferences.fromJson(const {}).effectiveShortcutBindings,
        PlayerShortcutBindings.defaults,
      );
      // Garbage entries never throw or reset the whole preference set.
      final degraded = PlaybackPreferences.fromJson(const {
        'playerShortcutBindings': {
          'mute': ['junk', {'key': -1}],
          'playPause': 'nope',
          'unknownAction': [],
        },
      });
      expect(
        degraded.effectiveShortcutBindings
            .slotsFor(PlayerShortcutAction.mute),
        [null, null],
      );
      expect(
        degraded.effectiveShortcutBindings
            .slotsFor(PlayerShortcutAction.playPause),
        PlayerShortcutBindings.defaults
            .slotsFor(PlayerShortcutAction.playPause),
      );
    });

    test('keyboard shortcuts preference defaults on and round-trips', () {
      expect(const PlaybackPreferences().keyboardShortcutsEnabled, isTrue);
      final off = const PlaybackPreferences().copyWith(
        keyboardShortcutsEnabled: false,
      );
      expect(
        PlaybackPreferences.fromJson(off.toJson()).keyboardShortcutsEnabled,
        isFalse,
      );
      // Older saved preferences without the key stay enabled.
      expect(
        PlaybackPreferences.fromJson(const {}).keyboardShortcutsEnabled,
        isTrue,
      );
    });
  });
}
