import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/app_layout.dart';

void main() {
  test('user-facing app version excludes the internal build number', () {
    expect(appVersion, '1.0.6');
    expect(formatAppVersion('1.0.6'), '1.0.6');
    expect(formatAppVersion(' 1.0.3 '), '1.0.3');
    expect(formatAppVersion(''), '1.0.6');
  });

  group('desktop poster density', () {
    test('keeps poster cards readable from HD to ultrawide widths', () {
      expect(desktopPosterColumnsForWidth(1366), 6);
      expect(desktopPosterColumnsForWidth(1920), 9);
      expect(desktopPosterColumnsForWidth(2560), 12);
      expect(desktopPosterColumnsForWidth(3440), 16);
    });

    test('caps extreme desktop widths and handles invalid constraints', () {
      expect(desktopPosterColumnsForWidth(5120), 16);
      expect(desktopPosterColumnsForWidth(double.infinity), 2);
      expect(desktopPosterColumnsForWidth(double.nan), 2);
      expect(desktopPosterColumnsForWidth(0), 2);
    });
  });

  group('all-source poster columns', () {
    test('one rule for every source; TV large screen is 5 across', () {
      // Chen 2027-01-01: 選項1 一併修改所有片源 一排5部.
      // Verification sources （劇兔/ppnix/gimyai劇迷...) previously
      // showed 6 across on TV through a denser formula.
      expect(posterColumnsForWidth(FormFactor.television, 760), 5);
      expect(posterColumnsForWidth(FormFactor.television, 620), 5);
      expect(posterColumnsForWidth(FormFactor.television, 619), 3);
      expect(posterColumnsForWidth(FormFactor.television, 420), 3);
      expect(posterColumnsForWidth(FormFactor.television, 419), 2);
      expect(posterColumnsForWidth(FormFactor.phone, 390), 3);
      expect(posterColumnsForWidth(FormFactor.phone, 800), 3);
      expect(posterColumnsForWidth(FormFactor.pad, 1280), 7);
      expect(posterColumnsForWidth(FormFactor.pad, 800), 4);
      expect(posterColumnsForWidth(FormFactor.window, 1366), 6);
      expect(posterColumnsForWidth(FormFactor.window, 1920), 9);
    });

    test('Windows default window is 5 across for every source', () {
      // Chen 2027-01-01: default 1280-wide Windows window (not
      // maximized) showed verification sources 4 across while
      // other sources showed 5, because verification grids
      // counted columns from the padded grid width and the home
      // catalog from the full catalog area. Both bases are now
      // the full catalog area (window minus side rail).
      const windowWidth = 1280.0;
      final catalogWidth =
          windowWidth -
          AppLayout.sideNavigationWidth(windowWidth, FormFactor.window);
      expect(posterColumnsForWidth(FormFactor.window, catalogWidth), 5);
      // The old padded basis (24 px padding each side) is what
      // produced 4; keep it documented so callers do not regress
      // to passing the padded width as the column basis.
      expect(posterColumnsForWidth(FormFactor.window, catalogWidth - 48), 4);
    });
  });

  group('interface mode resolution', () {
    test('auto selects TV before screen-size rules', () {
      expect(
        AppLayout.resolveFormFactor(
          mode: 'auto',
          detectedTelevision: true,
          screenSize: const Size(1920, 1080),
          desktopPlatform: false,
        ),
        FormFactor.television,
      );
    });

    test('auto treats an Android emulator as the TV test layout', () {
      expect(
        AppLayout.resolveFormFactor(
          mode: 'auto',
          detectedTelevision: false,
          detectedEmulator: true,
          screenSize: const Size(432, 768),
          desktopPlatform: false,
        ),
        FormFactor.television,
      );
      // The selected form factor is also what HomeScreen uses to open the
      // Redfruit Hot page and request its initial D-pad focus.
    });

    test('auto keeps physical phones on the phone layout', () {
      expect(
        AppLayout.resolveFormFactor(
          mode: 'auto',
          detectedTelevision: false,
          detectedEmulator: false,
          screenSize: const Size(432, 768),
          desktopPlatform: false,
        ),
        FormFactor.phone,
      );
    });

    test('auto adapts from a compact outer screen to a wide inner screen', () {
      final outerScreen = AppLayout.resolveFormFactor(
        mode: 'auto',
        detectedTelevision: false,
        screenSize: const Size(402, 874),
        desktopPlatform: false,
      );
      final innerScreen = AppLayout.resolveFormFactor(
        mode: 'auto',
        detectedTelevision: false,
        screenSize: const Size(760, 1040),
        desktopPlatform: false,
      );

      expect(outerScreen, FormFactor.phone);
      expect(innerScreen, FormFactor.pad);
    });

    test('auto distinguishes phone, pad and desktop computer', () {
      expect(
        AppLayout.resolveFormFactor(
          mode: 'auto',
          detectedTelevision: false,
          screenSize: const Size(390, 844),
          desktopPlatform: false,
        ),
        FormFactor.phone,
      );
      expect(
        AppLayout.resolveFormFactor(
          mode: 'auto',
          detectedTelevision: false,
          screenSize: const Size(800, 1280),
          desktopPlatform: false,
        ),
        FormFactor.pad,
      );
      expect(
        AppLayout.resolveFormFactor(
          mode: 'auto',
          detectedTelevision: false,
          screenSize: const Size(1440, 900),
          desktopPlatform: true,
        ),
        FormFactor.window,
      );
    });

    test('explicit modes override auto detection', () {
      const size = Size(1920, 1080);
      const modes = <String, FormFactor>{
        'phone': FormFactor.phone,
        'pad': FormFactor.pad,
        'television': FormFactor.television,
        'window': FormFactor.window,
      };
      for (final mode in modes.entries) {
        expect(
          AppLayout.resolveFormFactor(
            mode: mode.key,
            detectedTelevision: true,
            screenSize: size,
            desktopPlatform: true,
          ),
          mode.value,
          reason: 'mode=${mode.key}',
        );
      }
    });

    test('computer mode falls back to pad off desktop; legacy standard suppresses TV', () {
      expect(
        AppLayout.resolveFormFactor(
          mode: 'window',
          detectedTelevision: false,
          screenSize: const Size(400, 800),
          desktopPlatform: false,
        ),
        FormFactor.pad,
      );
      expect(
        AppLayout.resolveFormFactor(
          mode: 'standard',
          detectedTelevision: true,
          screenSize: const Size(800, 1280),
          desktopPlatform: false,
        ),
        FormFactor.pad,
      );
    });

    test('computer option is only shown on desktop platforms', () {
      final mobileOptions = AppLayout.availableDisplayModes(
        desktopPlatform: false,
      );
      expect(
        mobileOptions.keys,
        containsAll(['auto', 'television', 'phone', 'pad']),
      );
      expect(mobileOptions.containsKey('window'), isFalse);
      final desktopOptions = AppLayout.availableDisplayModes(desktopPlatform: true);
      expect(desktopOptions.containsKey('window'), isTrue);
      expect(desktopOptions['window'], '電腦');
      expect(
        AppLayout.displayModeLabel(
          'window',
          currentFactor: FormFactor.window,
          desktopPlatform: true,
        ),
        '電腦',
      );
    });
  });
  group('display mode labels', () {
    test('auto reports the currently applied layout', () {
      expect(
        AppLayout.displayModeLabel(
          'auto',
          currentFactor: FormFactor.phone,
          desktopPlatform: false,
        ),
        '自動偵測裝置・目前使用手機模式',
      );
      expect(
        AppLayout.displayModeLabel(
          'auto',
          currentFactor: FormFactor.pad,
          desktopPlatform: false,
        ),
        '自動偵測裝置・目前使用平板模式',
      );
      expect(
        AppLayout.displayModeLabel(
          'auto',
          currentFactor: FormFactor.television,
          desktopPlatform: false,
        ),
        '自動偵測裝置・目前使用電視模式',
      );
      expect(
        AppLayout.displayModeLabel(
          'auto',
          currentFactor: FormFactor.window,
          desktopPlatform: true,
        ),
        '自動偵測裝置・目前使用電腦模式',
      );
    });

    test('auto keeps the generic label until a layout is available', () {
      expect(AppLayout.displayModeLabel('auto'), '自動偵測裝置');
    });

    test('explicit mode label remains the selected mode', () {
      expect(
        AppLayout.displayModeLabel(
          'pad',
          currentFactor: FormFactor.television,
          desktopPlatform: false,
        ),
        '平板',
      );
    });
  });

  testWidgets('physical TV detection is retained when the user selects phone layout', (
    tester,
  ) async {
    var detectedTelevision = false;
    await tester.pumpWidget(
      MaterialApp(
        home: AppLayout(
          television: false,
          detectedTelevision: true,
          formFactor: FormFactor.phone,
          child: Builder(
            builder: (context) {
              detectedTelevision = AppLayout.isTelevisionDevice(context);
              return const SizedBox.shrink();
            },
          ),
        ),
      ),
    );
    expect(detectedTelevision, isTrue);
  });

}
