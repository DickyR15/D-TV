import 'dart:io';
import 'dart:typed_data';

import 'package:flutter/services.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import 'source_module_import.dart';

const hongguoBundledAsset = 'assets/hongguo/hongguo.js';
const hongguoLocalFilename = 'hongguo_no_login.js';

/// A fixed local drop location; no arbitrary URL or general JS importer.
String hongguoLocalModulePath(Directory root) =>
    p.join(root.path, 'D TV', 'hongguo', hongguoLocalFilename);

Future<String> preferredHongguoLocalPath() async =>
    hongguoLocalModulePath(await getApplicationSupportDirectory());

class HongguoModuleBytes {
  const HongguoModuleBytes(this.bytes, {required this.bundled});
  final Uint8List bytes;
  final bool bundled;
}

/// Only exact bytes of the configured module are eligible. Public builds
/// deliberately lack this optional asset; retain existing local installations.
Future<HongguoModuleBytes?> readBundledHongguo({AssetBundle? bundle}) async {
  try {
    final data = await (bundle ?? rootBundle).load(hongguoBundledAsset);
    if (data.lengthInBytes > sourceModuleImportLimit) return null;
    final bytes = data.buffer.asUint8List(data.offsetInBytes, data.lengthInBytes);
    if (!isPreferredHongguoModule(ImportedSourceModule.inspect(bytes))) return null;
    return HongguoModuleBytes(bytes, bundled: true);
  } catch (_) {
    return null;
  }
}

Future<HongguoModuleBytes?>? _bundledModule;

Future<HongguoModuleBytes?> readPreferredHongguo() async {
  final bundled = await (_bundledModule ??= readBundledHongguo());
  if (bundled != null) {
    return HongguoModuleBytes(Uint8List.fromList(bundled.bytes), bundled: true);
  }
  try {
    return readLocalHongguo(await getApplicationSupportDirectory());
  } catch (_) {
    return null;
  }
}

Future<HongguoModuleBytes?> readLocalHongguo(Directory root) async {
  // Existing reviewed cache retains priority. The named local drop file
  // is accepted only when it matches the exact same configured digest.
  final candidates = [
    p.join(root.path, 'D TV', 'imported-module-review',
        '$preferredHongguoModuleDigest.js'),
    hongguoLocalModulePath(root),
  ];
  for (final name in candidates) {
    try {
      final file = File(name);
      if (await FileSystemEntity.type(file.path, followLinks: false) !=
              FileSystemEntityType.file ||
          await file.length() > sourceModuleImportLimit) continue;
      final bytes = await file.readAsBytes();
      if (!isPreferredHongguoModule(ImportedSourceModule.inspect(bytes))) continue;
      return HongguoModuleBytes(bytes, bundled: false);
    } catch (_) {
      // Invalid or missing files do not prevent checking the next candidate.
    }
  }
  return null;
}
