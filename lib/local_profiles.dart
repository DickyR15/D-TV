import 'dart:convert';
import 'dart:isolate';
import 'dart:io' as io;
import 'dart:math';

import 'package:crypto/crypto.dart';
import 'package:flutter/services.dart';

import 'models.dart';

class LocalProfile {
  const LocalProfile({
    required this.id,
    required this.name,
    this.admin = false,
    this.sources = const [],
    this.download = true,
    this.salt = '',
    this.pinHash = '',
    this.updatedAt = 0,
  });
  final String id;
  final String name;
  final bool admin;
  final List<String> sources;
  final bool download;
  final String salt;
  final String pinHash;

  /// Unix epoch milliseconds of the last profile or PIN change.
  /// Zero denotes a legacy record that predates profile-directory sync.
  final int updatedAt;
  bool get protected => salt.isNotEmpty && pinHash.isNotEmpty;
  bool allows(String source) => admin || sources.contains(source);

  Map<String, dynamic> toJson() => {
    'id': id,
    'name': name,
    'admin': admin,
    'sources': (sources.toSet().toList()..sort()),
    'download': download,
    'salt': salt,
    'pinHash': pinHash,
    'updatedAt': updatedAt,
  };

  factory LocalProfile.fromJson(Map<String, dynamic> value) {
    final id = value['id'] as String;
    final name = (value['name'] as String).trim();
    final admin = value['admin'] == true;
    final storedSources = (value['sources'] as List).cast<String>().toSet();
    final sources = <String>{};
    for (final source in storedSources) {
      if (source == 'kanmovie') {
        sources.add('duoduo');
      } else if (source == 'hongguo-js') {
        // The JS module is the Hongguo source now.
        sources.add('hongguo');
      } else if (SourceSite.isKnown(source)) {
        sources.add(source);
      }
    }
    // Upgrade grant for newly added general (primary) sources: a
    // non-admin profile that already allowed every other general
    // source had full general access before the upgrade, so the new
    // general source follows instead of silently staying invisible.
    // A profile the admin deliberately restricted (any other general
    // source missing) is untouched, and restricted/adult sources are
    // never granted here. Add future general sources to this set in
    // the release that introduces them.
    const newPrimarySources = {
      'xykk',
      // 2026-12-20 general batch.
      'ppnix',
      // 2026-12-21 general addition.
      'gimyai',
      '123kubo',
      'maple',
    };
    if (!admin) {
      final otherPrimaries = SourceSite.primaryValues
          .map((site) => site.id)
          .where((id) => !newPrimarySources.contains(id));
      if (otherPrimaries.every(sources.contains)) {
        sources.addAll(newPrimarySources);
      }
    }
    final salt = value['salt'] as String? ?? '';
    final hash = value['pinHash'] as String? ?? '';
    final rawUpdatedAt = value['updatedAt'];
    final updatedAt = rawUpdatedAt is int ? rawUpdatedAt : 0;
    if ((value.containsKey('updatedAt') &&
            (value['updatedAt'] is! int || updatedAt < 0)) ||
        !RegExp(r'^[a-zA-Z0-9_-]{1,64}$').hasMatch(id) ||
        value['admin'] is! bool ||
        (value.containsKey('download') && value['download'] is! bool) ||
        name.isEmpty ||
        name.length > 40 ||
        admin != (id == 'default') ||
        sources.any((id) => !SourceSite.isKnown(id)) ||
        (salt.isEmpty != hash.isEmpty) ||
        (salt.isNotEmpty &&
            (!RegExp(r'^[a-f0-9]{32}$').hasMatch(salt) ||
                !RegExp(r'^[a-f0-9]{64}$').hasMatch(hash)))) {
      throw const FormatException('使用者配置無效');
    }
    return LocalProfile(
      id: id,
      name: name,
      admin: admin,
      sources: sources.toList(),
      download: value['download'] != false,
      salt: salt,
      pinHash: hash,
      updatedAt: updatedAt,
    );
  }
}

String randomProfileToken() {
  final random = Random.secure();
  return List.generate(
    16,
    (_) => random.nextInt(256).toRadixString(16).padLeft(2, '0'),
  ).join();
}

String _derivePin(String pin, String salt) {
  final key = Hmac(sha256, utf8.encode(pin));
  var value = key.convert([...utf8.encode(salt), 0, 0, 0, 1]).bytes;
  final result = List<int>.from(value);
  for (var i = 1; i < 120000; i++) {
    value = key.convert(value).bytes;
    for (var j = 0; j < result.length; j++) {
      result[j] ^= value[j];
    }
  }
  return result.map((byte) => byte.toRadixString(16).padLeft(2, '0')).join();
}

const MethodChannel _profileCryptoChannel = MethodChannel('duanju/device');

Future<String> hashProfilePin(String pin, String salt) async {
  if (io.Platform.isAndroid) {
    try {
      final nativeHash = await _profileCryptoChannel.invokeMethod<String>(
        'deriveProfilePinHash',
        {'pin': pin, 'salt': salt},
      );
      if (nativeHash != null &&
          RegExp(r'^[a-f0-9]{64}$').hasMatch(nativeHash)) {
        return nativeHash;
      }
    } on MissingPluginException {
      // Flutter tests and alternate Android hosts use the compatible Dart path.
    } on PlatformException {
      // Preserve password access if the native accelerator is unavailable.
    }
  }
  return Isolate.run(() => _derivePin(pin, salt));
}

Future<bool> checkProfilePin(LocalProfile profile, String pin) async {
  if (!profile.protected) return true;
  final actual = await hashProfilePin(pin, profile.salt);
  var difference = actual.length ^ profile.pinHash.length;
  for (var i = 0; i < actual.length && i < profile.pinHash.length; i++) {
    difference |= actual.codeUnitAt(i) ^ profile.pinHash.codeUnitAt(i);
  }
  return difference == 0;
}
