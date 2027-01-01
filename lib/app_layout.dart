import 'dart:async';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'app_navigation.dart';
import 'package:package_info_plus/package_info_plus.dart';

export 'app_build.dart';

const appVersion = '1.0.6';

/// Returns the user-facing version name without the internal build number.
String formatAppVersion(String versionName) {
  final normalized = versionName.trim();
  return normalized.isEmpty ? appVersion : normalized;
}

/// Layout family selected in settings or inferred from the active device.
enum FormFactor { phone, pad, window, television }

typedef SystemAccentColors = ({Color? light, Color? dark});

const _displayModeLabels = <String, String>{
  'auto': '自動偵測裝置',
  'television': '電視',
  'phone': '手機',
  'pad': '平板',
  'window': '電腦',
};

ThemeData televisionTheme(ThemeData theme) {
  final colors = theme.colorScheme;
  final focusSide = WidgetStateProperty.resolveWith<BorderSide?>(
    (states) => states.contains(WidgetState.focused)
        ? BorderSide(color: colors.primary, width: 3)
        : null,
  );
  // Focus is a navigation state, not a selected state. Keep its fill neutral
  // and use the orange border as a clear focus marker.
  final focusBackground = WidgetStateProperty.resolveWith<Color?>(
    (states) => states.contains(WidgetState.focused)
        ? colors.surfaceContainerHighest
        : null,
  );
  final button = ButtonStyle(
    side: focusSide,
    minimumSize: const WidgetStatePropertyAll(Size(52, 48)),
    textStyle: const WidgetStatePropertyAll(TextStyle(fontSize: 17)),
  );
  return theme.copyWith(
    focusColor: colors.surfaceContainerHighest,
    iconButtonTheme: IconButtonThemeData(
      style: button.copyWith(backgroundColor: focusBackground),
    ),
    filledButtonTheme: FilledButtonThemeData(style: button),
    outlinedButtonTheme: OutlinedButtonThemeData(style: button),
    textButtonTheme: TextButtonThemeData(
      style: button.copyWith(backgroundColor: focusBackground),
    ),
    inputDecorationTheme: theme.inputDecorationTheme.copyWith(
      focusedBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(16),
        borderSide: BorderSide(color: colors.primary, width: 3),
      ),
    ),
  );
}

/// Touch-first theme for pad / car head units (Chen 2026-12-31: 車機
/// 手指不好點). Main touch targets are at least 52dp; chips and list
/// rows grow their hit area, not only their text. Phone density and
/// TV remote focus (televisionTheme) are untouched.
ThemeData padTheme(ThemeData theme) {
  const button = ButtonStyle(
    minimumSize: WidgetStatePropertyAll(Size(52, 52)),
    padding: WidgetStatePropertyAll(
      EdgeInsets.symmetric(horizontal: 20, vertical: 14),
    ),
    textStyle: WidgetStatePropertyAll(TextStyle(fontSize: 16)),
  );
  return theme.copyWith(
    visualDensity: const VisualDensity(horizontal: 0, vertical: 1),
    iconButtonTheme: const IconButtonThemeData(
      style: ButtonStyle(
        minimumSize: WidgetStatePropertyAll(Size(52, 52)),
        padding: WidgetStatePropertyAll(EdgeInsets.all(14)),
      ),
    ),
    filledButtonTheme: const FilledButtonThemeData(style: button),
    outlinedButtonTheme: const OutlinedButtonThemeData(style: button),
    textButtonTheme: const TextButtonThemeData(style: button),
    chipTheme: theme.chipTheme.copyWith(
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
      labelStyle: const TextStyle(fontSize: 15.5),
    ),
    listTileTheme: const ListTileThemeData(
      minTileHeight: 68,
      contentPadding: EdgeInsets.symmetric(horizontal: 20, vertical: 8),
      titleTextStyle: TextStyle(fontSize: 16.5),
      subtitleTextStyle: TextStyle(fontSize: 14),
    ),
    popupMenuTheme: theme.popupMenuTheme.copyWith(
      textStyle: const TextStyle(fontSize: 16),
    ),
  );
}

class AppDevice {
  const AppDevice({
    this.television = false,
    this.emulator = false,
    this.emulatorIndicators = const [],
    this.version = appVersion,
  });
  final bool television;
  final bool emulator;
  final List<String> emulatorIndicators;
  final String version;
  static const channel = MethodChannel('duanju/device');

  static Future<AppDevice> detect({
    AppDevice fallback = const AppDevice(),
  }) async {
    if (defaultTargetPlatform != TargetPlatform.android) {
      try {
        final info = await PackageInfo.fromPlatform();
        return AppDevice(
          version: formatAppVersion(info.version),
        );
      } catch (_) {
        return fallback;
      }
    }
    try {
      final data = await channel
          .invokeMapMethod<String, dynamic>('deviceInfo')
          .timeout(const Duration(seconds: 2));
      final television = data?['television'];
      if (television is! bool) return fallback;
      final emulator = data?['emulator'];
      final emulatorIndicators = data?['emulatorIndicators'];
      final version = data?['version'];
      return AppDevice(
        television: television,
        emulator: emulator is bool ? emulator : fallback.emulator,
        emulatorIndicators: emulatorIndicators is List
            ? emulatorIndicators.whereType<String>().toList(growable: false)
            : fallback.emulatorIndicators,
        version: version is String && version.isNotEmpty
            ? version
            : fallback.version,
      );
    } on PlatformException {
      return fallback;
    } on MissingPluginException {
      return fallback;
    } on TimeoutException {
      return fallback;
    }
  }

  static Future<void> installApk(String filePath) async {
    if (defaultTargetPlatform != TargetPlatform.android) {
      throw UnsupportedError('APK 安裝只支援 Android');
    }
    await channel.invokeMethod<void>('installApk', {'path': filePath});
  }

  static Future<void> openExternalUrl(String value) async {
    final uri = Uri.tryParse(value);
    if (uri == null ||
        (uri.scheme != 'https' && uri.scheme != 'http') ||
        uri.host.isEmpty) {
      throw const FormatException('更新網址無效');
    }
    if (defaultTargetPlatform == TargetPlatform.android) {
      await channel.invokeMethod<void>('openExternalUrl', {
        'url': uri.toString(),
      });
      return;
    }
    if (Platform.isIOS) {
      await channel.invokeMethod<void>('openExternalUrl', {
        'url': uri.toString(),
      });
      return;
    }
    if (Platform.isWindows) {
      await Process.start(
        'cmd',
        ['/c', 'start', '', uri.toString()],
        runInShell: true,
        mode: ProcessStartMode.detached,
      );
      return;
    }
    if (Platform.isMacOS) {
      await Process.start(
        'open',
        [uri.toString()],
        mode: ProcessStartMode.detached,
      );
      return;
    }
    if (Platform.isLinux) {
      await Process.start(
        'xdg-open',
        [uri.toString()],
        mode: ProcessStartMode.detached,
      );
      return;
    }
    await Clipboard.setData(ClipboardData(text: uri.toString()));
  }

  static Future<double> getBrightness() async {
    if (defaultTargetPlatform != TargetPlatform.android &&
        defaultTargetPlatform != TargetPlatform.iOS) return 0.5;
    try {
      final value = await channel.invokeMethod<double>('getBrightness');
      return (value ?? 0.5).clamp(0.0, 1.0);
    } catch (_) {
      return 0.5;
    }
  }

  static Future<void> setBrightness(double brightness) async {
    if (defaultTargetPlatform != TargetPlatform.android &&
        defaultTargetPlatform != TargetPlatform.iOS) return;
    try {
      await channel.invokeMethod('setBrightness', {
        'brightness': brightness.clamp(0.01, 1.0),
      });
    } catch (_) {}
  }

  static Future<void> resetBrightness() async {
    if (defaultTargetPlatform != TargetPlatform.android &&
        defaultTargetPlatform != TargetPlatform.iOS) return;
    try {
      await channel.invokeMethod('resetBrightness');
    } catch (_) {}
  }

  static Future<SystemAccentColors> systemAccentColors() async {
    const supported = {
      TargetPlatform.android,
      TargetPlatform.iOS,
      TargetPlatform.windows,
      TargetPlatform.macOS,
    };
    if (!supported.contains(defaultTargetPlatform)) {
      return (light: null, dark: null);
    }
    Color? decode(Object? value) {
      if (value is int) return Color(value & 0xFFFFFFFF);
      if (value is num) return Color(value.toInt() & 0xFFFFFFFF);
      return null;
    }
    try {
      final value = await channel.invokeMethod<Object?>('systemAccentColor');
      if (value is Map) {
        final light = decode(value['light']);
        final dark = decode(value['dark']);
        return (light: light ?? dark, dark: dark ?? light);
      }
      final accent = decode(value);
      return (light: accent, dark: accent);
    } catch (_) {
      return (light: null, dark: null);
    }
  }

  static Future<bool> compatibleRendering() async {
    if (defaultTargetPlatform != TargetPlatform.android) return false;
    try {
      return await channel.invokeMethod<bool>('compatibleRendering') ?? false;
    } catch (_) {
      return false;
    }
  }

  static Future<bool> setCompatibleRendering(bool enabled) async {
    if (defaultTargetPlatform != TargetPlatform.android) return false;
    try {
      await channel.invokeMethod('setCompatibleRendering', {
        'enabled': enabled,
      });
      return true;
    } catch (_) {
      return false;
    }
  }
}

/// Keeps desktop poster cards readable on wide and ultrawide monitors.
int desktopPosterColumnsForWidth(double width) {
  if (!width.isFinite || width <= 0) return 2;
  // A 214 px minimum rhythm (about 200 px tile width after grid spacing)
  // prevents 21:9 displays from squeezing text into overly narrow posters.
  return ((width + 18) / 214).floor().clamp(2, 16).toInt();
}

/// The one poster-column rule for every source catalog (Chen
/// 2027-01-01: 所有片源一排 5 部 on his Android TV; verification
/// sources previously used a denser TV formula and showed 6).
/// [width] is the catalog area width before grid padding (the
/// home catalog basis; padded grid widths must pass the full
/// area as columnWidth or they lose a column at threshold
/// widths). TV: 5 columns at
/// >=620, 3 at >=420, else 2. Phone stays 3; pad/window scale
/// with width. No source may override this.
int posterColumnsForWidth(FormFactor formFactor, double width) =>
    switch (formFactor) {
      FormFactor.phone => 3,
      FormFactor.pad => (width / 180).floor().clamp(4, 9).toInt(),
      FormFactor.window => desktopPosterColumnsForWidth(width),
      FormFactor.television => width >= 620 ? 5 : width >= 420 ? 3 : 2,
    };

class AppLayout extends InheritedWidget {
  const AppLayout({
    super.key,
    required this.television,
    this.detectedTelevision,
    this.detectedEmulator = false,
    this.formFactor,
    this.version = appVersion,
    required super.child,
  });

  /// Kept for older call sites and tests. New app entry points should pass
  /// [formFactor] so all screens use the same explicit layout decision.
  final bool television;
  /// Physical device classification, independent of the user-selected layout.
  final bool? detectedTelevision;
  /// Physical Android emulator identity, independent of the selected UI mode.
  final bool detectedEmulator;
  final FormFactor? formFactor;
  final String version;

  static bool get isDesktopPlatform => switch (defaultTargetPlatform) {
    TargetPlatform.windows ||
    TargetPlatform.macOS ||
    TargetPlatform.linux => true,
    _ => false,
  };

  static Map<String, String> availableDisplayModes({bool? desktopPlatform}) {
    final desktop = desktopPlatform ?? isDesktopPlatform;
    return {
      for (final entry in _displayModeLabels.entries)
        if (entry.key != 'window' || desktop) entry.key: entry.value,
    };
  }

  static FormFactor _inferFromSize(Size size, {required bool desktop}) {
    if (desktop) return size.width >= 600 ? FormFactor.window : FormFactor.phone;
    return size.shortestSide >= 600 ? FormFactor.pad : FormFactor.phone;
  }

  /// Mirrors the upstream app's device mode rules while preserving D-TV's TV
  /// remote navigation. Legacy "standard" explicitly suppresses TV UI.
  static FormFactor resolveFormFactor({
    required String mode,
    required bool detectedTelevision,
    required Size screenSize,
    bool detectedEmulator = false,
    bool? desktopPlatform,
  }) {
    final desktop = desktopPlatform ?? isDesktopPlatform;
    switch (mode) {
      case 'television':
        return FormFactor.television;
      case 'phone':
        return FormFactor.phone;
      case 'pad':
        return FormFactor.pad;
      case 'window':
        return desktop ? FormFactor.window : FormFactor.pad;
      case 'standard':
        return _inferFromSize(screenSize, desktop: desktop);
      case 'auto':
      default:
        // Android emulators are also D-TV's remote/TV-layout test targets.
        // Explicit phone, pad, window and standard modes above still override
        // this automatic emulator classification.
        if (detectedTelevision || detectedEmulator) {
          return FormFactor.television;
        }
        return _inferFromSize(screenSize, desktop: desktop);
    }
  }

  static FormFactor formFactorOf(BuildContext context) {
    final layout = context.dependOnInheritedWidgetOfExactType<AppLayout>();
    if (layout != null) {
      return layout.formFactor ??
          (layout.television ? FormFactor.television : FormFactor.phone);
    }
    final size = MediaQuery.maybeOf(context)?.size ?? Size.zero;
    return resolveFormFactor(
      mode: 'auto',
      detectedTelevision: false,
      screenSize: size,
    );
  }

  static bool isTelevision(BuildContext context) =>
      formFactorOf(context) == FormFactor.television;

  static bool isTelevisionDevice(BuildContext context) {
    final layout = context.dependOnInheritedWidgetOfExactType<AppLayout>();
    return layout?.detectedTelevision ?? layout?.television ?? false;
  }

  static bool isAndroidEmulator(BuildContext context) =>
      context.getInheritedWidgetOfExactType<AppLayout>()?.detectedEmulator ??
      false;
  static bool isPhone(BuildContext context) =>
      formFactorOf(context) == FormFactor.phone;
  static bool isPad(BuildContext context) =>
      formFactorOf(context) == FormFactor.pad;
  static bool isWindow(BuildContext context) =>
      formFactorOf(context) == FormFactor.window;
  static bool isWide(BuildContext context) =>
      formFactorOf(context) == FormFactor.pad ||
      formFactorOf(context) == FormFactor.window;

  /// Side navigation width. Pad/car screens scale with the logical
  /// width so labels (紅果熱播榜…) never truncate; TV and desktop
  /// window keep their established fixed rails.
  static double sideNavigationWidth(double width, FormFactor formFactor) =>
      switch (formFactor) {
        FormFactor.television => 176,
        FormFactor.pad => (width * 0.19).clamp(208.0, 264.0).toDouble(),
        // Windows/macOS share this rail: narrow windows stay compact,
        // wide windows widen so labels never truncate.
        FormFactor.window => (width * 0.16).clamp(168.0, 240.0).toDouble(),
        _ => 168,
      };

  /// Content column cap for 設定與備份 and its sub-pages. Pad/car,
  /// TV and window screens use most of the width instead of a
  /// phone-width column; phone keeps 720. Chen 2027-01-01: TV
  /// settings layout matches tablet.
  static double contentMaxWidth(double width, FormFactor formFactor) =>
      formFactor == FormFactor.pad ||
          formFactor == FormFactor.window ||
          formFactor == FormFactor.television
      ? (width * 0.94).clamp(720.0, 1120.0).toDouble()
      : 720;

  static String displayModeLabel(
    String mode, {
    FormFactor? currentFactor,
    bool? desktopPlatform,
  }) {
    final desktop = desktopPlatform ?? isDesktopPlatform;
    if (mode == 'auto') {
      final detectedLabel = currentFactor == null
          ? null
          : _displayModeLabels[currentFactor.name];
      if (detectedLabel == null) return _displayModeLabels['auto']!;
      return '${_displayModeLabels['auto']}・目前使用$detectedLabel模式';
    }
    final key = mode == 'standard'
        ? currentFactor?.name ?? 'auto'
        : mode == 'window' && !desktop
        ? 'pad'
        : mode;
    return _displayModeLabels[key] ?? _displayModeLabels['auto']!;
  }

  static Future<String?> chooseDisplayMode(
    BuildContext context, {
    required String currentMode,
  }) {
    final options = availableDisplayModes();
    var selected = currentMode;
    if (selected == 'standard' ||
        selected == 'window' && !isDesktopPlatform) {
      selected = formFactorOf(context).name;
    }
    if (!options.containsKey(selected)) selected = 'auto';

    return showDialog<String>(
      context: context,
      builder: (dialogContext) => DialogRouteBackHandler(
        onBack: () => Navigator.of(dialogContext).pop(),
        child: SimpleDialog(
        title: const Text('介面模式'),
        children: [
          for (final entry in options.entries)
            ListTile(
              autofocus: entry.key == selected,
              selected: entry.key == selected,
              title: Text(entry.value),
              trailing: entry.key == selected
                  ? const Icon(Icons.check_rounded)
                  : null,
              onTap: () => Navigator.of(dialogContext).pop(entry.key),
            ),
        ],
        ),
      ),
    );
  }

  static String versionOf(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<AppLayout>()?.version ??
      appVersion;

  @override
  bool updateShouldNotify(AppLayout oldWidget) =>
      television != oldWidget.television ||
      detectedTelevision != oldWidget.detectedTelevision ||
      detectedEmulator != oldWidget.detectedEmulator ||
      formFactor != oldWidget.formFactor ||
      version != oldWidget.version;
}
