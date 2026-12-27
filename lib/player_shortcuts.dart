import 'package:flutter/services.dart';

/// Player actions that can be bound to keyboard shortcuts on desktop.
///
/// The defaults preserve the bindings D-TV shipped before customisation:
/// Space/K, PageUp/PageDown, arrows (5 seconds, hold for temporary 2x),
/// J/L (10 seconds), Up/Down volume, M mute and F/F11 fullscreen.
/// Escape (close menu / leave fullscreen / back) and the media keys stay
/// fixed and are never offered for rebinding, so television remotes and
/// the back behaviour cannot be broken from this setting.
enum PlayerShortcutAction {
  playPause,
  nextEpisode,
  previousEpisode,
  seekForward,
  seekBackward,
  seekForward10,
  seekBackward10,
  volumeUp,
  volumeDown,
  mute,
  fullscreen,
}

String playerShortcutActionLabel(PlayerShortcutAction action) =>
    switch (action) {
      PlayerShortcutAction.playPause => '播放／暫停',
      PlayerShortcutAction.nextEpisode => '下一集',
      PlayerShortcutAction.previousEpisode => '上一集',
      PlayerShortcutAction.seekForward => '快進 5 秒',
      PlayerShortcutAction.seekBackward => '快退 5 秒',
      PlayerShortcutAction.seekForward10 => '快進 10 秒',
      PlayerShortcutAction.seekBackward10 => '快退 10 秒',
      PlayerShortcutAction.volumeUp => '增加音量',
      PlayerShortcutAction.volumeDown => '降低音量',
      PlayerShortcutAction.mute => '靜音／取消靜音',
      PlayerShortcutAction.fullscreen => '全螢幕',
    };

/// One recorded key combination: a logical key plus its modifiers.
/// Matching is exact, so plain `F` and `Ctrl + F` are different bindings.
class PlayerKeyBinding {
  const PlayerKeyBinding(
    this.keyId, {
    this.control = false,
    this.alt = false,
    this.shift = false,
    this.meta = false,
  });

  factory PlayerKeyBinding.of(
    LogicalKeyboardKey key, {
    bool control = false,
    bool alt = false,
    bool shift = false,
    bool meta = false,
  }) => PlayerKeyBinding(
    key.keyId,
    control: control,
    alt: alt,
    shift: shift,
    meta: meta,
  );

  final int keyId;
  final bool control;
  final bool alt;
  final bool shift;
  final bool meta;

  LogicalKeyboardKey get key => LogicalKeyboardKey(keyId);

  bool get isModifierOnly => _modifierKeyIds.contains(keyId);

  String get label {
    final parts = <String>[
      if (control) 'Ctrl',
      if (alt) 'Alt',
      if (shift) 'Shift',
      if (meta) 'Meta',
      playerKeyLabel(key),
    ];
    return parts.join(' + ');
  }

  Map<String, dynamic> toJson() => {
    'key': keyId,
    if (control) 'control': true,
    if (alt) 'alt': true,
    if (shift) 'shift': true,
    if (meta) 'meta': true,
  };

  /// Tolerant parse: anything malformed returns null instead of throwing,
  /// so one bad entry can never reset the whole playback preference set.
  static PlayerKeyBinding? tryFromJson(Object? value) {
    if (value is! Map) return null;
    final keyId = value['key'];
    if (keyId is! int || keyId <= 0) return null;
    bool flag(String name) => value[name] == true;
    final binding = PlayerKeyBinding(
      keyId,
      control: flag('control'),
      alt: flag('alt'),
      shift: flag('shift'),
      meta: flag('meta'),
    );
    if (binding.isModifierOnly) return null;
    if (playerShortcutReservedReason(binding) != null) return null;
    return binding;
  }

  @override
  bool operator ==(Object other) =>
      other is PlayerKeyBinding &&
      other.keyId == keyId &&
      other.control == control &&
      other.alt == alt &&
      other.shift == shift &&
      other.meta == meta;

  @override
  int get hashCode => Object.hash(keyId, control, alt, shift, meta);

  @override
  String toString() => 'PlayerKeyBinding($label)';
}

final _modifierKeyIds = <int>{
  LogicalKeyboardKey.control.keyId,
  LogicalKeyboardKey.controlLeft.keyId,
  LogicalKeyboardKey.controlRight.keyId,
  LogicalKeyboardKey.alt.keyId,
  LogicalKeyboardKey.altLeft.keyId,
  LogicalKeyboardKey.altRight.keyId,
  LogicalKeyboardKey.shift.keyId,
  LogicalKeyboardKey.shiftLeft.keyId,
  LogicalKeyboardKey.shiftRight.keyId,
  LogicalKeyboardKey.meta.keyId,
  LogicalKeyboardKey.metaLeft.keyId,
  LogicalKeyboardKey.metaRight.keyId,
  LogicalKeyboardKey.capsLock.keyId,
  LogicalKeyboardKey.numLock.keyId,
  LogicalKeyboardKey.scrollLock.keyId,
  LogicalKeyboardKey.fn.keyId,
  LogicalKeyboardKey.fnLock.keyId,
};

bool playerKeyIsModifier(LogicalKeyboardKey key) =>
    _modifierKeyIds.contains(key.keyId);

String playerKeyLabel(LogicalKeyboardKey key) {
  final special = <int, String>{
    LogicalKeyboardKey.space.keyId: '空白鍵',
    LogicalKeyboardKey.arrowLeft.keyId: '←',
    LogicalKeyboardKey.arrowRight.keyId: '→',
    LogicalKeyboardKey.arrowUp.keyId: '↑',
    LogicalKeyboardKey.arrowDown.keyId: '↓',
    LogicalKeyboardKey.pageUp.keyId: 'Page Up',
    LogicalKeyboardKey.pageDown.keyId: 'Page Down',
    LogicalKeyboardKey.escape.keyId: 'Esc',
    LogicalKeyboardKey.enter.keyId: 'Enter',
    LogicalKeyboardKey.numpadEnter.keyId: 'Enter（數字鍵盤）',
    LogicalKeyboardKey.tab.keyId: 'Tab',
    LogicalKeyboardKey.backspace.keyId: '退格鍵',
    LogicalKeyboardKey.delete.keyId: 'Delete',
    LogicalKeyboardKey.home.keyId: 'Home',
    LogicalKeyboardKey.end.keyId: 'End',
    LogicalKeyboardKey.insert.keyId: 'Insert',
    LogicalKeyboardKey.capsLock.keyId: 'Caps Lock',
    LogicalKeyboardKey.comma.keyId: ',',
    LogicalKeyboardKey.period.keyId: '.',
    LogicalKeyboardKey.slash.keyId: '/',
    LogicalKeyboardKey.backslash.keyId: r'\',
    LogicalKeyboardKey.semicolon.keyId: ';',
    LogicalKeyboardKey.quote.keyId: "'",
    LogicalKeyboardKey.bracketLeft.keyId: '[',
    LogicalKeyboardKey.bracketRight.keyId: ']',
    LogicalKeyboardKey.minus.keyId: '-',
    LogicalKeyboardKey.equal.keyId: '=',
    LogicalKeyboardKey.backquote.keyId: '`',
  };
  final named = special[key.keyId];
  if (named != null) return named;
  final label = key.keyLabel.trim();
  if (label.isNotEmpty) return label.toUpperCase();
  return '按鍵 ${key.keyId}';
}

/// Why [binding] may not be assigned to a player action, or null when it
/// is free to use. Reserved keys keep navigation, confirmation, the
/// desktop tab/search shortcuts and television remote keys intact.
String? playerShortcutReservedReason(PlayerKeyBinding binding) {
  if (binding.isModifierOnly) {
    return '請再按下一個主要按鍵，不能只綁修飾鍵。';
  }
  final keyId = binding.keyId;
  if (keyId == LogicalKeyboardKey.escape.keyId ||
      keyId == LogicalKeyboardKey.goBack.keyId) {
    return 'Esc／返回鍵固定用於關閉選單、退出全螢幕或返回，無法改綁。';
  }
  if (keyId == LogicalKeyboardKey.enter.keyId ||
      keyId == LogicalKeyboardKey.numpadEnter.keyId ||
      keyId == LogicalKeyboardKey.select.keyId ||
      keyId == LogicalKeyboardKey.gameButtonA.keyId) {
    return 'Enter／確定鍵固定用於確認操作，無法改綁，以免影響遙控器與按鈕操作。';
  }
  if (keyId == LogicalKeyboardKey.tab.keyId) {
    return 'Tab 固定用於移動操作焦點，無法改綁。';
  }
  if (keyId == LogicalKeyboardKey.f1.keyId &&
      !binding.control &&
      !binding.alt &&
      !binding.shift &&
      !binding.meta) {
    return 'F1 固定用於顯示桌面快捷鍵說明，無法改綁。';
  }
  if (_mediaKeyIds.contains(keyId)) {
    return '媒體鍵固定用於系統播放控制，無法改綁。';
  }
  if (binding.control &&
      !binding.alt &&
      !binding.shift &&
      !binding.meta &&
      _desktopNavigationKeyIds.contains(keyId)) {
    return '此組合鍵已用於桌面導覽（切換分頁／搜尋），無法改綁。';
  }
  return null;
}

final _mediaKeyIds = <int>{
  LogicalKeyboardKey.mediaPlayPause.keyId,
  LogicalKeyboardKey.mediaPlay.keyId,
  LogicalKeyboardKey.mediaPause.keyId,
  LogicalKeyboardKey.mediaStop.keyId,
  LogicalKeyboardKey.mediaTrackNext.keyId,
  LogicalKeyboardKey.mediaTrackPrevious.keyId,
  LogicalKeyboardKey.mediaFastForward.keyId,
  LogicalKeyboardKey.mediaRewind.keyId,
  LogicalKeyboardKey.audioVolumeUp.keyId,
  LogicalKeyboardKey.audioVolumeDown.keyId,
  LogicalKeyboardKey.audioVolumeMute.keyId,
};

final _desktopNavigationKeyIds = <int>{
  LogicalKeyboardKey.digit1.keyId,
  LogicalKeyboardKey.digit2.keyId,
  LogicalKeyboardKey.digit3.keyId,
  LogicalKeyboardKey.digit4.keyId,
  LogicalKeyboardKey.digit5.keyId,
  LogicalKeyboardKey.digit6.keyId,
  LogicalKeyboardKey.digit7.keyId,
  LogicalKeyboardKey.keyF.keyId,
  LogicalKeyboardKey.keyK.keyId,
};

/// The two key slots recorded for every [PlayerShortcutAction].
///
/// Instances are immutable; [assign] returns a new set. A binding may
/// belong to only one action/slot at a time — assigning a binding that
/// is already used elsewhere removes it from its previous slot, which
/// is what the conflict prompt in the settings page confirms first.
class PlayerShortcutBindings {
  const PlayerShortcutBindings(this._slots);

  final Map<PlayerShortcutAction, List<PlayerKeyBinding?>> _slots;

  static const int slotCount = 2;

  static PlayerKeyBinding _key(LogicalKeyboardKey key) =>
      PlayerKeyBinding(key.keyId);

  static final PlayerShortcutBindings defaults = PlayerShortcutBindings({
    PlayerShortcutAction.playPause: [
      _key(LogicalKeyboardKey.space),
      _key(LogicalKeyboardKey.keyK),
    ],
    PlayerShortcutAction.nextEpisode: [
      _key(LogicalKeyboardKey.pageDown),
      null,
    ],
    PlayerShortcutAction.previousEpisode: [
      _key(LogicalKeyboardKey.pageUp),
      null,
    ],
    PlayerShortcutAction.seekForward: [
      _key(LogicalKeyboardKey.arrowRight),
      null,
    ],
    PlayerShortcutAction.seekBackward: [
      _key(LogicalKeyboardKey.arrowLeft),
      null,
    ],
    PlayerShortcutAction.seekForward10: [_key(LogicalKeyboardKey.keyL), null],
    PlayerShortcutAction.seekBackward10: [_key(LogicalKeyboardKey.keyJ), null],
    PlayerShortcutAction.volumeUp: [_key(LogicalKeyboardKey.arrowUp), null],
    PlayerShortcutAction.volumeDown: [
      _key(LogicalKeyboardKey.arrowDown),
      null,
    ],
    PlayerShortcutAction.mute: [_key(LogicalKeyboardKey.keyM), null],
    PlayerShortcutAction.fullscreen: [
      _key(LogicalKeyboardKey.keyF),
      _key(LogicalKeyboardKey.f11),
    ],
  });

  List<PlayerKeyBinding?> slotsFor(PlayerShortcutAction action) =>
      List<PlayerKeyBinding?>.unmodifiable(
        _slots[action] ??
            defaults._slots[action] ??
            const <PlayerKeyBinding?>[null, null],
      );

  PlayerKeyBinding? bindingFor(PlayerShortcutAction action, int slot) {
    final slots = slotsFor(action);
    if (slot < 0 || slot >= slots.length) return null;
    return slots[slot];
  }

  /// Where [binding] is currently used, if anywhere.
  ({PlayerShortcutAction action, int slot})? ownerOf(
    PlayerKeyBinding binding,
  ) {
    for (final action in PlayerShortcutAction.values) {
      final slots = slotsFor(action);
      for (var slot = 0; slot < slots.length; slot++) {
        if (slots[slot] == binding) return (action: action, slot: slot);
      }
    }
    return null;
  }

  PlayerShortcutAction? actionFor(PlayerKeyBinding binding) =>
      ownerOf(binding)?.action;

  bool get isDefault => this == defaults;

  /// Returns a copy with [binding] (or null to clear) in the given slot.
  /// The same binding is removed from any other slot it occupied.
  PlayerShortcutBindings assign(
    PlayerShortcutAction action,
    int slot,
    PlayerKeyBinding? binding,
  ) {
    final next = <PlayerShortcutAction, List<PlayerKeyBinding?>>{
      for (final entry in PlayerShortcutAction.values)
        entry: List<PlayerKeyBinding?>.of(slotsFor(entry)),
    };
    if (binding != null) {
      for (final slots in next.values) {
        for (var i = 0; i < slots.length; i++) {
          if (slots[i] == binding) slots[i] = null;
        }
      }
    }
    next[action]![slot] = binding;
    return PlayerShortcutBindings(next);
  }

  /// Returns a copy with one action restored to its default slots.
  /// Defaults that another action currently owns are taken back, so the
  /// result never contains the same binding twice.
  PlayerShortcutBindings restoreAction(PlayerShortcutAction action) {
    var result = this;
    final defaultSlots = defaults.slotsFor(action);
    for (var slot = 0; slot < slotCount; slot++) {
      result = result.assign(action, slot, defaultSlots[slot]);
    }
    return result;
  }

  Map<String, dynamic> toJson() => {
    for (final action in PlayerShortcutAction.values)
      action.name: [
        for (final binding in slotsFor(action)) binding?.toJson(),
      ],
  };

  /// Tolerant parse for retained/older settings: a missing value means
  /// defaults (installs from before customisation), a malformed action
  /// falls back to that action's defaults, and duplicate or reserved
  /// bindings are dropped rather than failing the whole preference set.
  factory PlayerShortcutBindings.fromJson(Object? value) {
    if (value is! Map) return defaults;
    final seen = <PlayerKeyBinding>{};
    final slots = <PlayerShortcutAction, List<PlayerKeyBinding?>>{};
    for (final action in PlayerShortcutAction.values) {
      final raw = value[action.name];
      if (raw is! List) {
        slots[action] = List<PlayerKeyBinding?>.of(defaults.slotsFor(action));
        for (final binding in slots[action]!) {
          if (binding != null) seen.add(binding);
        }
        continue;
      }
      final parsed = <PlayerKeyBinding?>[null, null];
      for (var slot = 0; slot < slotCount && slot < raw.length; slot++) {
        final binding = PlayerKeyBinding.tryFromJson(raw[slot]);
        if (binding != null && seen.add(binding)) parsed[slot] = binding;
      }
      slots[action] = parsed;
    }
    return PlayerShortcutBindings(slots);
  }

  @override
  bool operator ==(Object other) {
    if (other is! PlayerShortcutBindings) return false;
    for (final action in PlayerShortcutAction.values) {
      final mine = slotsFor(action);
      final theirs = other.slotsFor(action);
      for (var slot = 0; slot < slotCount; slot++) {
        if (mine[slot] != theirs[slot]) return false;
      }
    }
    return true;
  }

  @override
  int get hashCode => Object.hashAll([
    for (final action in PlayerShortcutAction.values) ...slotsFor(action),
  ]);
}
