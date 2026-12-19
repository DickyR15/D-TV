import 'package:flutter_test/flutter_test.dart';

import 'package:hgtv/playback_preferences.dart';
import 'package:hgtv/player_interactions.dart';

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
    test('shortcut list matches the implemented bindings', () {
      final keys = playerKeyboardShortcuts.map((entry) => entry.$1).toList();
      expect(keys, contains('空白鍵／K'));
      expect(keys, contains('J／L'));
      expect(keys, contains('←／→'));
      expect(keys, contains('↑／↓'));
      expect(keys, contains('M'));
      expect(keys, contains('F／F11'));
      expect(keys, contains('Esc'));
      final actions = {
        for (final entry in playerKeyboardShortcuts) entry.$1: entry.$2,
      };
      expect(actions['J／L'], contains('10 秒'));
      expect(actions['←／→'], contains('5 秒'));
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
